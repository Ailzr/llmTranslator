package configs

import (
	"llmTranslator/logHelper"
	"os"
	"path/filepath"
)

// Init 初始化配置目录并读取配置文件（不再通过 init() 触发副作用）。
func Init() {
	workDir, err := os.Getwd()
	if err != nil {
		logHelper.Error("获取工作目录失败: %v", err)
		return
	}

	configDir := filepath.Join(workDir, "configs")
	configFilePath = filepath.Join(configDir, "setting.json")

	if err = os.MkdirAll(configDir, 0755); err != nil {
		logHelper.Error("创建configs文件夹错误: %v", err)
		return
	}

	if _, err = os.Stat(configFilePath); os.IsNotExist(err) {
		createDefaultConfig()
	} else if err != nil {
		logHelper.Error("检查配置文件状态错误: %v", err)
	}

	LoadSettingByFile()
	logHelper.Info("config load success")
}
