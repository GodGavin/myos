// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CtlHost is the loader-side adapter used by the module-management command
// interpreter. The interpreter owns generation and route policy; the host owns
// mapping images, calling module entries and physically unmapping modules.
type CtlHost interface {
	// Load maps an image and registers it with the host, returning its entry
	// name/address and an opaque token used by Sym/Unload.
	Load(path string) (entryName string, entryAddr uintptr, token any, err error)
	// Call invokes a module function with the host ABI wrapper.
	Call(addr uintptr, a, b int) int
	// Sym resolves a module symbol by name.
	Sym(token any, name string) (uintptr, bool)
	// Unload physically unmaps a retired module; it must refuse (error) when
	// a goroutine, heap object or global still references the module.
	Unload(token any) error
	// Hold registers a host-side uintptr reference to addr; Drop removes it.
	// Used to demonstrate conservative physical-unload refusal.
	Hold(addr uintptr)
	Drop(addr uintptr)
	// Out prints one line of command output.
	Out(format string, args ...any)
}

type ctlGen struct {
	id        uint64
	gen       *Generation
	path      string
	entryName string
	entryAddr uintptr
	token     any
	unmapped  bool
	held      bool
}

type ctlState struct {
	host      CtlHost
	mgr       *GenerationManager
	gens      map[uint64]*ctlGen
	order     []uint64
	routeHeld map[string]uint64
}

// errCtlQuit is returned by the quit/exit command to stop the interpreter.
var errCtlQuit = fmt.Errorf("quit")

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// RunCtl executes module-management commands from scriptPath ("-" or "" means
// stdin). In script mode every command is echoed as "myos> ..." before its
// result. When stdin is a terminal, RunCtl prints an interactive "myos> "
// prompt instead and keeps reading until quit/exit or EOF.
func RunCtl(host CtlHost, scriptPath string) error {
	var r io.Reader = os.Stdin
	interactive := false
	if scriptPath != "" && scriptPath != "-" {
		f, err := os.Open(scriptPath)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	} else {
		interactive = stdinIsTerminal()
	}
	st := &ctlState{
		host:      host,
		mgr:       NewGenerationManager(),
		gens:      map[uint64]*ctlGen{},
		routeHeld: map[string]uint64{},
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		if interactive {
			host.Out("myos> ")
		}
		if !sc.Scan() {
			break
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !interactive {
			host.Out("myos> %s\n", line)
		}
		if err := st.exec(line); err != nil {
			if err == errCtlQuit {
				break
			}
			host.Out("error: %v\n", err)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return nil
}

// RunCtlString executes a newline-separated command script held in memory.
// The live CLI mode uses it to forward arguments such as "live 1000 0".
func RunCtlString(host CtlHost, script string) error {
	st := &ctlState{
		host:      host,
		mgr:       NewGenerationManager(),
		gens:      map[uint64]*ctlGen{},
		routeHeld: map[string]uint64{},
	}
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		host.Out("myos> %s\n", line)
		if err := st.exec(line); err != nil {
			if err == errCtlQuit {
				return nil
			}
			host.Out("error: %v\n", err)
		}
	}
	return nil
}

func (st *ctlState) gen(id uint64) (*ctlGen, error) {
	cg := st.gens[id]
	if cg == nil {
		return nil, fmt.Errorf("generation %d not found", id)
	}
	return cg, nil
}

func (st *ctlState) loadGen(path string, switchTo bool) (*ctlGen, error) {
	name, addr, tok, err := st.host.Load(path)
	if err != nil {
		return nil, err
	}
	g := st.mgr.Add(name)
	cg := &ctlGen{id: g.ID, gen: g, path: path, entryName: name, entryAddr: addr, token: tok}
	st.gens[g.ID] = cg
	st.order = append(st.order, g.ID)
	if switchTo {
		if err := st.mgr.Switch(g.ID); err != nil {
			return nil, err
		}
	}
	return cg, nil
}

// runLive is a long-running service demo. It keeps serving two named routes
// and periodically performs a full hot update: load a new generation, switch
// the api route, verify the new generation, roll back to prove the old one is
// still callable, switch forward again, then drain, retire and physically
// unload the previous api generation. cycles == 0 runs until interrupted
// (Ctrl+C) or EOF on an interactive stdin.
func (st *ctlState) runLive(intervalMs, cycles int, pathA, pathB string) error {
	if pathA == "" {
		pathA = "research/proto/build/mod79a-meta.myx"
	}
	if pathB == "" {
		pathB = "research/proto/build/mod79b-meta.myx"
	}
	base, err := st.loadGen(pathA, false)
	if err != nil {
		return err
	}
	api, err := st.loadGen(pathB, false)
	if err != nil {
		return err
	}
	if err := st.mgr.Activate(base.id); err != nil {
		return err
	}
	if err := st.mgr.SetRoute("admin", base.id); err != nil {
		return err
	}
	if err := st.mgr.SetRoute("api", api.id); err != nil {
		return err
	}
	forever := cycles == 0
	st.host.Out("live-demo-started interval=%dms cycles=%d (Ctrl+C to stop)\n", intervalMs, cycles)
	st.host.Out("live: gen %d (%s) = current default + route admin; gen %d (%s) = route api\n", base.id, base.entryName, api.id, api.entryName)
	callRoute := func(route string) (int, error) {
		g, err := st.mgr.AcquireRoute(route)
		if err != nil {
			return 0, err
		}
		id := st.mgr.Routes()[route]
		cg, err := st.gen(id)
		if err != nil {
			st.mgr.Release(g)
			return 0, err
		}
		r := st.host.Call(cg.entryAddr, 0, 0)
		st.mgr.Release(g)
		return r, nil
	}
	prevAPI := api
	tick := 0
	for {
		tick++
		ts := time.Now().Format("15:04:05.000")
		g, err := st.mgr.Acquire()
		if err != nil {
			return err
		}
		rdef := st.host.Call(base.entryAddr, 0, 0)
		st.mgr.Release(g)
		rapi, err := callRoute("api")
		if err != nil {
			return err
		}
		radmin, err := callRoute("admin")
		if err != nil {
			return err
		}
		st.host.Out("[live %s tick %d] default=%d api=%d admin=%d\n", ts, tick, rdef, rapi, radmin)

		if tick%4 == 0 {
			nextPath := pathA
			if (tick/4)%2 == 0 {
				nextPath = pathB
			}
			next, err := st.loadGen(nextPath, false)
			if err != nil {
				return err
			}
			if err := st.mgr.SwitchRoute("api", next.id); err != nil {
				return err
			}
			rnew, err := callRoute("api")
			if err != nil {
				return err
			}
			if err := st.mgr.RollbackRoute("api"); err != nil {
				return err
			}
			rprev, err := callRoute("api")
			if err != nil {
				return err
			}
			if err := st.mgr.SwitchRoute("api", next.id); err != nil {
				return err
			}
			rnew2, err := callRoute("api")
			if err != nil {
				return err
			}
			st.host.Out("[live %s tick %d] hot-update: gen %d -> route api: new=%d rollback=%d new-again=%d\n", ts, tick, next.id, rnew, rprev, rnew2)

			if prevAPI.id != st.mgr.Current() {
				if err := st.mgr.Drain(prevAPI.id); err != nil {
					return err
				}
				if err := st.mgr.Retire(prevAPI.id); err != nil {
					return err
				}
				addr := prevAPI.entryAddr
				prevAPI.entryAddr = 0
				if err := st.host.Unload(prevAPI.token); err != nil {
					prevAPI.entryAddr = addr
					st.host.Out("[live %s tick %d] unload gen %d refused: %v (kept mapped)\n", ts, tick, prevAPI.id, err)
				} else {
					prevAPI.unmapped = true
					st.host.Out("[live %s tick %d] unload gen %d: ok (mapping released)\n", ts, tick, prevAPI.id)
				}
			}
			prevAPI = next
		}
		if tick%7 == 0 {
			g, err := st.mgr.AcquireID(base.id)
			if err != nil {
				return err
			}
			err = st.mgr.Retire(base.id)
			st.mgr.Release(g)
			st.host.Out("[live %s tick %d] retire gen %d while refs=1 -> %v\n", ts, tick, base.id, err)
		}
		if !forever && tick >= cycles {
			break
		}
		time.Sleep(time.Duration(intervalMs) * time.Millisecond)
	}
	st.host.Out("live-demo-ok ticks=%d\n", tick)
	return nil
}

func (st *ctlState) exec(line string) error {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	cmd := fields[0]
	arg := func(i int) string {
		if i < len(fields) {
			return fields[i]
		}
		return ""
	}
	idArg := func(i int, def uint64) (uint64, error) {
		s := arg(i)
		if s == "" {
			return def, nil
		}
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("bad generation id %q", s)
		}
		return v, nil
	}
	switch cmd {
	case "help":
		st.host.Out("commands: load update activate switch rollback run acquire release drain retire hold drop unload list status route call live echo sleep quit exit\n")
	case "quit", "exit":
		return errCtlQuit
	case "echo":
		st.host.Out("%s\n", strings.TrimSpace(strings.TrimPrefix(line, "echo")))
	case "sleep":
		ms, _ := strconv.Atoi(arg(1))
		time.Sleep(time.Duration(ms) * time.Millisecond)
	case "live":
		intervalMs := 1000
		if v, err := strconv.Atoi(arg(1)); err == nil && v > 0 {
			intervalMs = v
		}
		cycles := 0
		if v, err := strconv.Atoi(arg(2)); err == nil && v >= 0 {
			cycles = v
		}
		pathA, pathB := arg(3), arg(4)
		return st.runLive(intervalMs, cycles, pathA, pathB)
	case "load", "update":
		if len(fields) < 2 {
			return fmt.Errorf("usage: %s <image.myx>", cmd)
		}
		cg, err := st.loadGen(fields[1], cmd == "update")
		if err != nil {
			return err
		}
		if cmd == "update" {
			st.host.Out("gen %d loaded and switched: %s\n", cg.id, cg.entryName)
		} else {
			st.host.Out("gen %d loaded: %s\n", cg.id, cg.entryName)
		}
	case "activate", "switch":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		if id == 0 {
			return fmt.Errorf("usage: %s <generation-id>", cmd)
		}
		if err := st.mgr.Activate(id); err != nil {
			return err
		}
		st.host.Out("default route -> gen %d\n", id)
	case "rollback":
		if err := st.mgr.Rollback(); err != nil {
			return err
		}
		st.host.Out("default route rolled back -> gen %d\n", st.mgr.Current())
	case "run":
		id, err := idArg(1, st.mgr.Current())
		if err != nil {
			return err
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		if cg.unmapped {
			return fmt.Errorf("generation %d is unmapped", id)
		}
		r := st.host.Call(cg.entryAddr, 0, 0)
		st.host.Out("run gen %d: %s() = %d\n", id, cg.entryName, r)
	case "acquire":
		id, err := idArg(1, st.mgr.Current())
		if err != nil {
			return err
		}
		var g *Generation
		if arg(1) == "" {
			g, err = st.mgr.Acquire()
		} else {
			g, err = st.mgr.AcquireID(id)
		}
		if err != nil {
			return err
		}
		st.host.Out("acquire gen %d: refs=%d\n", g.ID, g.Refs())
	case "release":
		id, err := idArg(1, st.mgr.Current())
		if err != nil {
			return err
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		st.mgr.Release(cg.gen)
		st.host.Out("release gen %d: refs=%d\n", id, cg.gen.Refs())
	case "drain":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		if id == 0 {
			return fmt.Errorf("usage: drain <generation-id>")
		}
		if err := st.mgr.Drain(id); err != nil {
			return err
		}
		st.host.Out("drained gen %d: refs=0\n", id)
	case "retire":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		if id == 0 {
			return fmt.Errorf("usage: retire <generation-id>")
		}
		if err := st.mgr.Retire(id); err != nil {
			return err
		}
		st.host.Out("retired gen %d\n", id)
	case "hold":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		st.host.Hold(cg.entryAddr)
		cg.held = true
		st.host.Out("hold gen %d: host-side uintptr reference registered\n", id)
	case "drop":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		st.host.Drop(cg.entryAddr)
		cg.held = false
		st.host.Out("drop gen %d: host-side reference removed\n", id)
	case "unload":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		if id == 0 {
			return fmt.Errorf("usage: unload <generation-id>")
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		if cg.unmapped {
			return fmt.Errorf("generation %d is already unmapped", id)
		}
		if state, ok := st.mgr.State(id); !ok || state != GenRetired {
			return fmt.Errorf("generation %d is not retired (state=%v); retire before physical unload", id, state)
		}
		// Clear the interpreter's heap-held entry address so the conservative
		// heap scan only sees genuine external references.
		addr := cg.entryAddr
		cg.entryAddr = 0
		if err := st.host.Unload(cg.token); err != nil {
			cg.entryAddr = addr
			return fmt.Errorf("unload refused: %w", err)
		}
		cg.unmapped = true
		st.host.Out("unload gen %d: ok (mapping released)\n", id)
	case "list":
		st.host.Out("id  entry                          state     refs  flags\n")
		for _, id := range st.order {
			cg := st.gens[id]
			state, _ := st.mgr.State(id)
			flags := ""
			if id == st.mgr.Current() {
				flags += " current"
			}
			for name, rid := range st.mgr.Routes() {
				if rid == id {
					flags += " route:" + name
				}
			}
			if cg.held {
				flags += " held"
			}
			if cg.unmapped {
				flags += " unmapped"
			}
			st.host.Out("%-3d %-30s %-9s %-5d%s\n", id, cg.entryName, stateString(state), cg.gen.Refs(), flags)
		}
	case "status":
		st.host.Out("current=%d previous=%d\n", st.mgr.Current(), st.mgr.Previous())
		routes := st.mgr.Routes()
		names := make([]string, 0, len(routes))
		for n := range routes {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			st.host.Out("route %s -> gen %d\n", n, routes[n])
		}
		for _, id := range st.order {
			if cg := st.gens[id]; cg.held {
				st.host.Out("held gen %d (%s)\n", id, cg.entryName)
			}
		}
	case "route":
		return st.execRoute(fields)
	case "call":
		id, err := idArg(1, 0)
		if err != nil {
			return err
		}
		if id == 0 || len(fields) < 3 {
			return fmt.Errorf("usage: call <generation-id> <symbol> [a] [b]")
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		if cg.unmapped {
			return fmt.Errorf("generation %d is unmapped", id)
		}
		addr, ok := st.host.Sym(cg.token, fields[2])
		if !ok {
			return fmt.Errorf("symbol %q not found in generation %d", fields[2], id)
		}
		a, _ := strconv.Atoi(arg(3))
		b, _ := strconv.Atoi(arg(4))
		r := st.host.Call(addr, a, b)
		st.host.Out("call gen %d %s(%d,%d) = %d\n", id, fields[2], a, b, r)
	default:
		return fmt.Errorf("unknown command %q (try help)", cmd)
	}
	return nil
}

func (st *ctlState) execRoute(fields []string) error {
	sub := ""
	if len(fields) > 1 {
		sub = fields[1]
	}
	switch sub {
	case "list":
		routes := st.mgr.Routes()
		names := make([]string, 0, len(routes))
		for n := range routes {
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) == 0 {
			st.host.Out("no named routes\n")
		}
		for _, n := range names {
			st.host.Out("route %s -> gen %d\n", n, routes[n])
		}
	case "set", "switch":
		if len(fields) < 4 {
			return fmt.Errorf("usage: route %s <name> <generation-id>", sub)
		}
		id, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			return fmt.Errorf("bad generation id %q", fields[3])
		}
		if err := st.mgr.SetRoute(fields[2], id); err != nil {
			return err
		}
		st.host.Out("route %s -> gen %d\n", fields[2], id)
	case "rollback":
		if len(fields) < 3 {
			return fmt.Errorf("usage: route rollback <name>")
		}
		if err := st.mgr.RollbackRoute(fields[2]); err != nil {
			return err
		}
		routes := st.mgr.Routes()
		st.host.Out("route %s rolled back -> gen %d\n", fields[2], routes[fields[2]])
	case "acquire":
		if len(fields) < 3 {
			return fmt.Errorf("usage: route acquire <name>")
		}
		g, err := st.mgr.AcquireRoute(fields[2])
		if err != nil {
			return err
		}
		st.routeHeld[fields[2]] = g.ID
		st.host.Out("acquire route %s: gen %d refs=%d\n", fields[2], g.ID, g.Refs())
	case "release":
		if len(fields) < 3 {
			return fmt.Errorf("usage: route release <name>")
		}
		id, ok := st.routeHeld[fields[2]]
		if !ok {
			return fmt.Errorf("route %q has no acquired reference", fields[2])
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		st.mgr.Release(cg.gen)
		delete(st.routeHeld, fields[2])
		st.host.Out("release route %s: gen %d refs=%d\n", fields[2], id, cg.gen.Refs())
	case "run":
		if len(fields) < 3 {
			return fmt.Errorf("usage: route run <name>")
		}
		id, ok := st.mgr.Routes()[fields[2]]
		if !ok {
			return fmt.Errorf("route %q not found", fields[2])
		}
		cg, err := st.gen(id)
		if err != nil {
			return err
		}
		if cg.unmapped {
			return fmt.Errorf("generation %d is unmapped", id)
		}
		r := st.host.Call(cg.entryAddr, 0, 0)
		st.host.Out("run route %s -> gen %d: %s() = %d\n", fields[2], id, cg.entryName, r)
	default:
		return fmt.Errorf("unknown route subcommand %q", sub)
	}
	return nil
}

func stateString(s GenerationState) string {
	switch s {
	case GenReady:
		return "Ready"
	case GenActive:
		return "Active"
	case GenDraining:
		return "Draining"
	case GenRetired:
		return "Retired"
	}
	return fmt.Sprintf("state(%d)", s)
}
