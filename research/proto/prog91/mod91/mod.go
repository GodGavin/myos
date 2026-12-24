package mod91

import (
	"io"
	"net"
	"time"
)

func Run() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 1
	}
	defer ln.Close()
	done := make(chan int, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- 2
			return
		}
		defer c.Close()
		buf := make([]byte, 5)
		if _, err := io.ReadFull(c, buf); err != nil {
			done <- 3
			return
		}
		if string(buf) != "hello" {
			done <- 4
			return
		}
		if _, err := c.Write([]byte("ok")); err != nil {
			done <- 5
			return
		}
		done <- 42
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		return 6
	}
	defer c.Close()
	if _, err := c.Write([]byte("hello")); err != nil {
		return 7
	}
	buf := make([]byte, 2)
	if _, err := io.ReadFull(c, buf); err != nil {
		return 8
	}
	if string(buf) != "ok" {
		return 9
	}
	select {
	case r := <-done:
		return r
	case <-time.After(3 * time.Second):
		return 10
	}
}
