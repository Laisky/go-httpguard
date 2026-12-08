package httpguard

import "github.com/spf13/viper"

// Settings holds the YAML file settings and command-line overrides.
// Load it before constructing the controller and serving requests.
var Settings = viper.New()
