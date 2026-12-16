package config

// SmtpEnabled reports whether outgoing mail is configured.
func (c *Config) SmtpEnabled() bool {
	return c.options.SmtpEnabled && c.options.SmtpHost != ""
}

// SmtpHost returns the SMTP relay host.
func (c *Config) SmtpHost() string {
	return c.options.SmtpHost
}

// SmtpPort returns the SMTP relay port (default 25).
func (c *Config) SmtpPort() int {
	if c.options.SmtpPort <= 0 {
		return 25
	}

	return c.options.SmtpPort
}

// SmtpUsername returns the SMTP relay username.
func (c *Config) SmtpUsername() string {
	return c.options.SmtpUsername
}

// SmtpPassword returns the SMTP relay password.
func (c *Config) SmtpPassword() string {
	return c.options.SmtpPassword
}

// SmtpFrom returns the sender address of outgoing mails.
func (c *Config) SmtpFrom() string {
	return c.options.SmtpFrom
}

// SmtpTLS reports whether implicit TLS is used for the SMTP relay.
func (c *Config) SmtpTLS() bool {
	return c.options.SmtpTLS
}
