package main

import "testing"

func TestLoadTLSConfig(t *testing.T) {
	// 只检查环境变量的读取，不访问本机证书或私钥。
	tests := []struct {
		name     string
		certFile string
		keyFile  string
		wantErr  bool
	}{
		{"both configured", "server.crt", "server.key", false},
		{"missing certificate", "", "server.key", true},
		{"missing private key", "server.crt", "", true},
		{"both missing", "", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TLS_CERT_FILE", tc.certFile)
			t.Setenv("TLS_KEY_FILE", tc.keyFile)

			cfg, err := loadTLSConfig()
			if (err != nil) != tc.wantErr {
				t.Fatalf("loadTLSConfig returned error = %t, want %t", err != nil, tc.wantErr)
			}
			if !tc.wantErr && (cfg.certFile != tc.certFile || cfg.keyFile != tc.keyFile) {
				t.Error("configured TLS paths were not preserved")
			}
		})
	}
}
