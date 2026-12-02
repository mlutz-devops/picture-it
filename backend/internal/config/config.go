package config

import (
	"github.com/spf13/viper"
)

type Config struct {
	Port          string `mapstructure:"port"`
	RedisHost     string `mapstructure:"redis_host"`
	RedisPort     string `mapstructure:"redis_port"`
	RedisPassword string `mapstructure:"redis_password"`
	FrontendDir   string `mapstructure:"frontend_dir"`
}

func LoadConfig(path string) (Config, error) {
	var config Config
	viper := viper.New()

	viper.SetDefault("port", "8080")
	viper.SetDefault("redis_host", "localhost")
	viper.SetDefault("redis_port", "6379")
	viper.SetDefault("redis_password", "password")
	viper.SetDefault("frontend_dir", "../frontend")
	viper.AutomaticEnv()

	_ = viper.BindEnv("redis_host", "REDIS_HOST")
	_ = viper.BindEnv("redis_port", "REDIS_PORT")
	_ = viper.BindEnv("redis_password", "REDIS_PASSWORD")
	_ = viper.BindEnv("frontend_dir", "FRONTEND_DIR")

	viper.SetConfigFile(path)
	if err := viper.ReadInConfig(); err != nil {
		return config, err
	}

	err := viper.Unmarshal(&config)
	return config, err
}
