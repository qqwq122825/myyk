package main

import (
	"ykgo.local/core/internal/app"
	"ykgo.local/core/internal/console"
	_ "ykgo.local/core/internal/module/echo"
)

func main() { app.Main("api", console.Console{}) }
