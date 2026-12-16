package config

var Conf *Config

type Config struct {
	Server    ServerConfig     `mapstructure:"server"`
	Databases []DatabaseConfig `mapstructure:"databases"`
	Log       LogConfig        `mapstructure:"log"`
}

type ServerConfig struct {
	Port         int   `mapstructure:"port"`
	WorkerID     int64 `mapstructure:"worker_id"`
	DatacenterID int64 `mapstructure:"datacenter_id"`
}

type DatabaseConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	Name     string `mapstructure:"name"`
}

type LogConfig struct {
	Level string `mapstructure:"level"`
}
