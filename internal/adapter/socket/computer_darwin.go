package socket

import "syscall"

// computer tells this computer, as long as it runs, from any other that has the
// same files. Its name would not do, as a Mac gets another on another network.
func computer() (string, error) { return syscall.Sysctl("kern.bootsessionuuid") }
