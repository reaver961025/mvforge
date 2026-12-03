package guiapi

import (
	"os"
	"time"
)

func osStat(p string) (os.FileInfo, error) { return os.Stat(p) }

func timeNow() time.Time { return time.Now() }
