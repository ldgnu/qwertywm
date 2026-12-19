package helper

import "net"

func dialUnixHelper(path string) (helperConn, error) {
	return net.Dial("unix", path)
}
