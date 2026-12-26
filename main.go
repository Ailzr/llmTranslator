package main

import (
	"llmTranslator/configs"
	"llmTranslator/ui"
)

func main() {
	configs.Init()
	ui.Init()
	ui.ShowAndRun()
}
