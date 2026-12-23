package atomic

// MyOSNoCopy aliases the unexported noCopy type so the MyOS host loader can
// obtain the canonical host type descriptor for modules whose inlined
// sync/atomic code references sync/atomic.noCopy.
type MyOSNoCopy = noCopy
