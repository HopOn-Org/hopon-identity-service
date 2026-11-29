package config

type Config struct {
	GCSBucketName         string
	GCSDocumentBucketName string
	Database              DatabaseConfig
	Keycloak              KeycloakConfig
	OTPVerifierSecret     string
	InternalToken         string
	AppInternalToken      string
	LogOTPCodes           bool
}

type KeycloakConfig struct{ BaseURL, Realm, ClientSecret string }

type DatabaseConfig struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	SSLMode  string
}
