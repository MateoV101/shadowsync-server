package e2e

import "time"

func sleepMS(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }
