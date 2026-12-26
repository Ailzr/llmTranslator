package configs

import (
	"github.com/spf13/viper"
	"llmTranslator/logHelper"
	"os"
	"path/filepath"
)

func init() {
	workDir, err := os.Getwd()
	if err != nil {
		logHelper.Error("获取工作目录失败: %v", err)
		return
	}

	configDir := filepath.Join(workDir, "configs")
	configFilePath = filepath.Join(configDir, "setting.json")

	// 设置配置文件名和路径
	viper.SetConfigName("setting")
	viper.AddConfigPath(configDir)
	viper.SetConfigType("json")

	if err = os.MkdirAll(configDir, 0755); err != nil {
		logHelper.Error("创建configs文件夹错误: %v", err)
		return
	}

	if _, err = os.Stat(configFilePath); os.IsNotExist(err) {
		createDefaultConfig()
	} else if err != nil {
		logHelper.Error("检查配置文件状态错误: %v", err)
	}

	// 读取配置信息
	LoadSettingByFile()

	// 如果无错误，显示配置文件读取成功
	logHelper.Info("config load success")

	if err = os.MkdirAll(filepath.Join(workDir, "tmp_img"), 0755); err != nil {
		logHelper.Error("创建tmp_img文件夹错误: %v", err)
		return
	}
}
