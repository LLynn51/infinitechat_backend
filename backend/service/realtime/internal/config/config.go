package config

type Config struct {
	Name           string
	Host           string
	Port           int
	WebSocketPort  int
	DataSource     string
	OTPSecret      string
	AutoMigrate    bool
	AllowedOrigins []string
}
