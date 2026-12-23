package os

// MyOSDirInfo aliases the unexported directory-info type so the MyOS host
// loader can obtain the canonical host type descriptor for modules whose
// inlined os package code references *os.dirInfo.
type MyOSDirInfo = dirInfo
