package protocol

import "os"

func readSchema() ([]byte, error) { return os.ReadFile("../../../protocol/eddy-protocol.v1.json") }
