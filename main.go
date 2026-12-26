package main

import (
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/ui"
)

func main() {
	defer logHelper.RecoverPanic("main")
	configs.Init()
	ui.Init()
	ui.ShowAndRun()
}
