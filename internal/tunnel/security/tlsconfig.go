// Package security 提供隧道控制面与对外监听 TLS 辅助。
// 仅服务 internal/tunnel，不进入网关数据面。
package security

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// IsYN 判断库表/配置开关是否为开启（仅 "Y" 为真）。
func IsYN(v string) bool {
	return strings.TrimSpace(v) == "Y"
}

// Deref 解引用可选字符串。
func Deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// LoadServerTLS 从磁盘文件加载服务端证书（兼容旧配置）。
func LoadServerTLS(certFile, keyFile string) (*tls.Config, error) {
	certFile = strings.TrimSpace(certFile)
	keyFile = strings.TrimSpace(keyFile)
	if certFile == "" || keyFile == "" {
		return nil, fmt.Errorf("tls enabled but cert/key file is empty")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load tls key pair: %w", err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// LoadServerTLSFromPEM 从 PEM 文本加载服务端证书（前端上传入库后使用）。
func LoadServerTLSFromPEM(certPEM, keyPEM string) (*tls.Config, error) {
	certPEM = strings.TrimSpace(certPEM)
	keyPEM = strings.TrimSpace(keyPEM)
	if certPEM == "" || keyPEM == "" {
		return nil, fmt.Errorf("tls enabled but cert/key content is empty")
	}
	cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, fmt.Errorf("parse tls key pair pem: %w", err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// ResolveServerTLS 优先使用库内 PEM 内容，其次回退磁盘路径（历史兼容）。
func ResolveServerTLS(certContent, keyContent, certFile, keyFile string) (*tls.Config, error) {
	if strings.TrimSpace(certContent) != "" && strings.TrimSpace(keyContent) != "" {
		return LoadServerTLSFromPEM(certContent, keyContent)
	}
	return LoadServerTLS(certFile, keyFile)
}

// ClientTLSConfig 构造客户端 TLS 配置（系统根证书）。
func ClientTLSConfig(serverName string) *tls.Config {
	return &tls.Config{
		ServerName: strings.TrimSpace(serverName),
		MinVersion: tls.VersionTLS12,
	}
}

// appendCAPool 将 PEM 追加到系统根证书池。
func appendCAPool(pemBytes []byte) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("append tls ca pem failed")
	}
	return pool, nil
}

// ClientTLSConfigWithCA 构造客户端 TLS 配置，可选附加自定义 CA（磁盘路径，兼容旧配置）。
func ClientTLSConfigWithCA(serverName, caFile string) (*tls.Config, error) {
	return ClientTLSConfigWithCAPEM(serverName, "", caFile)
}

// ClientTLSConfigWithCAPEM 优先使用 CA PEM 内容，其次 CA 文件路径。
func ClientTLSConfigWithCAPEM(serverName, caContent, caFile string) (*tls.Config, error) {
	cfg := ClientTLSConfig(serverName)
	caContent = strings.TrimSpace(caContent)
	if caContent != "" {
		pool, err := appendCAPool([]byte(caContent))
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = pool
		return cfg, nil
	}
	caFile = strings.TrimSpace(caFile)
	if caFile == "" {
		return cfg, nil
	}
	pemBytes, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read tls ca file: %w", err)
	}
	pool, err := appendCAPool(pemBytes)
	if err != nil {
		return nil, err
	}
	cfg.RootCAs = pool
	return cfg, nil
}

// DialTCPOrTLS 按是否启用 TLS 建立到 addr 的连接（caFile 为磁盘路径兼容参数）。
func DialTCPOrTLS(addr string, timeout time.Duration, tlsEnable bool, serverName, caFile string) (net.Conn, error) {
	return DialTCPOrTLSWithCAPEM(addr, timeout, tlsEnable, serverName, "", caFile)
}

// DialTCPOrTLSWithCAPEM 支持 CA PEM 内容优先。
func DialTCPOrTLSWithCAPEM(addr string, timeout time.Duration, tlsEnable bool, serverName, caContent, caFile string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	if !tlsEnable {
		return dialer.Dial("tcp", addr)
	}
	host := serverName
	if host == "" {
		var err error
		host, _, err = net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
	}
	tlsCfg, err := ClientTLSConfigWithCAPEM(host, caContent, caFile)
	if err != nil {
		return nil, err
	}
	return tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
}

// DialContextTCPOrTLS 支持 context 取消的拨号。
func DialContextTCPOrTLS(ctx context.Context, dialer *net.Dialer, addr string, tlsEnable bool, serverName, caFile string) (net.Conn, error) {
	return DialContextTCPOrTLSWithCAPEM(ctx, dialer, addr, tlsEnable, serverName, "", caFile)
}

// DialContextTCPOrTLSWithCAPEM 支持 CA PEM 内容优先。
func DialContextTCPOrTLSWithCAPEM(ctx context.Context, dialer *net.Dialer, addr string, tlsEnable bool, serverName, caContent, caFile string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{}
	}
	if !tlsEnable {
		return dialer.DialContext(ctx, "tcp", addr)
	}
	host := serverName
	if host == "" {
		var err error
		host, _, err = net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
	}
	tlsCfg, err := ClientTLSConfigWithCAPEM(host, caContent, caFile)
	if err != nil {
		return nil, err
	}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(raw, tlsCfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return tlsConn, nil
}

// ListenTCPOrTLS 创建 TCP 监听；tlsEnable 时套 TLS（仅磁盘路径，兼容旧调用）。
func ListenTCPOrTLS(network, addr string, tlsEnable bool, certFile, keyFile string) (net.Listener, error) {
	return ListenTCPOrTLSResolved(network, addr, tlsEnable, "", "", certFile, keyFile)
}

// ListenTCPOrTLSResolved 优先 PEM 内容，其次磁盘路径。
func ListenTCPOrTLSResolved(network, addr string, tlsEnable bool, certContent, keyContent, certFile, keyFile string) (net.Listener, error) {
	netw := strings.ToLower(strings.TrimSpace(network))
	if netw == "" {
		netw = "tcp"
	}
	if strings.HasPrefix(netw, "udp") && tlsEnable {
		return nil, fmt.Errorf("tls is not supported for udp listener")
	}
	ln, err := net.Listen(netw, addr)
	if err != nil {
		return nil, err
	}
	if !tlsEnable {
		return ln, nil
	}
	cfg, err := ResolveServerTLS(certContent, keyContent, certFile, keyFile)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	return WrapListenerTLS(ln, cfg), nil
}

// WrapListenerTLS 在已有 TCP listener 上套 TLS。
func WrapListenerTLS(ln net.Listener, cfg *tls.Config) net.Listener {
	return tls.NewListener(ln, cfg)
}
