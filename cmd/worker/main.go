package main

import (
	"ykgo.local/core/internal/app"
	_ "ykgo.local/core/internal/module/echo"
	_ "ykgo.local/core/internal/module/moying"
)

func main() { app.Main("worker", nil) }
