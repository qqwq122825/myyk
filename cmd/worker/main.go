package main

import (
	"ykgo.local/core/internal/app"
	_ "ykgo.local/core/internal/module/echo"
)

func main() { app.Main("worker", nil) }
