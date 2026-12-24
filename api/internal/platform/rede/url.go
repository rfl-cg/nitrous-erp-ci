package rede

import (
	"net"
	"net/url"
	"strings"
)

// MotivoURL diz por que ValidarURL recusou um endereço. Quem chama escolhe a própria mensagem pelo motivo (o texto para a pessoa é do
// ponto de uso: webhook, retorno do OAuth, link de campanha…); a conferência em si é uma só (DUP-232).
type MotivoURL int

const (
	URLOk        MotivoURL = iota // o endereço vale com as regras pedidas
	URLInvalida                   // não é um endereço que url.Parse leia
	URLEsquema                    // o esquema não é o permitido (só http e https; só https com SoHTTPS; http só em máquina local com HTTPLocal)
	URLSemHost                    // sem nome de servidor (ExigeHost)
	URLUsuario                    // com «usuário:senha@» (SemUsuario)
	URLFragmento                  // com «#...» (SemFragmento)
	URLQuery                      // com «?...» (SemQuery)
	URLPorta                      // com «:porta» (SemPorta)
	URLLonga                      // maior que MaxBytes
	URLIP                         // o servidor é um IP literal (SemIP)
)

// Regras escolhe o que ValidarURL confere além do esquema http ou https (sempre). Cada campo ligado é uma condição a mais; o zero
// aceita qualquer endereço http(s) que url.Parse leia.
type Regras struct {
	SoHTTPS      bool // só https (sem isto: http e https)
	HTTPLocal    bool // com SoHTTPS, aceita http quando o servidor é localhost, 127.0.0.1 ou ::1 (desenvolvimento e apps nativos)
	SemUsuario   bool // recusa «usuário:senha@»
	SemFragmento bool // recusa «#...»
	SemQuery     bool // recusa «?...» (um «?» solto no fim, sem nada depois, não conta)
	SemPorta     bool // recusa «:porta» (um «:» solto no fim, sem número, não conta)
	SemIP        bool // recusa servidor que é um IP literal (IPv4 ou IPv6); «localhost» e nomes não são IP
	ExigeHost    bool // exige o nome do servidor (sem ele, também cai o endereço «opaco», como «https:x»)
	MaxBytes     int  // recusa endereço maior que isto, em bytes; zero não limita
}

// ValidarURL confere um endereço http(s) que veio de fora (webhook, retorno do OAuth, link de campanha, URL da loja…) pelas regras
// pedidas e devolve o endereço lido. Em caso de recusa devolve nil e o motivo; a primeira condição que falha define o motivo, na
// ordem: leitura, servidor, esquema, usuário, fragmento, consulta, porta, IP, tamanho. O texto vai como veio (quem precisa aparar
// espaços apara antes). Isto só olha a forma do endereço: o destino (IP interno, DNS, redirecionamento) é de Politica e SemRedirecionar.
func ValidarURL(bruto string, r Regras) (*url.URL, MotivoURL) {
	u, err := url.Parse(bruto)
	if err != nil {
		return nil, URLInvalida
	}
	host := u.Hostname()
	if r.ExigeHost && host == "" {
		return nil, URLSemHost
	}
	if !esquemaPermitido(u, r) {
		return nil, URLEsquema
	}
	switch {
	case r.SemUsuario && u.User != nil:
		return nil, URLUsuario
	case r.SemFragmento && u.Fragment != "":
		return nil, URLFragmento
	case r.SemQuery && u.RawQuery != "":
		return nil, URLQuery
	case r.SemPorta && u.Port() != "":
		return nil, URLPorta
	case r.SemIP && net.ParseIP(host) != nil:
		return nil, URLIP
	case r.MaxBytes > 0 && len(bruto) > r.MaxBytes:
		return nil, URLLonga
	}
	return u, URLOk
}

func esquemaPermitido(u *url.URL, r Regras) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return !r.SoHTTPS || (r.HTTPLocal && ehLocal(u.Hostname()))
	}
	return false
}

// ehLocal diz se o nome de servidor é a própria máquina (comparação exata, como o OAuth sempre fez).
func ehLocal(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "::1" }

// EhHTTPS diz se o texto começa por «https://». É a conferência do endereço público do próprio servidor (configuração), que já vem
// escrito por quem instala; para um endereço que veio de fora use ValidarURL.
func EhHTTPS(s string) bool { return strings.HasPrefix(s, "https://") }

// EhHTTP diz se o endereço já lido (por ValidarURL) usa http puro, sem TLS.
func EhHTTP(u *url.URL) bool { return u.Scheme == "http" }

// URLDeAPI escolhe a raiz da API de um conector: fora de produção, a URL de teste (servidor falso), sem a barra final; em produção, ou sem
// URL de teste, a padrão. Produção ignora a URL de teste de propósito: ela nunca pode redirecionar chamadas reais.
func URLDeAPI(producao bool, teste, padrao string) string {
	if !producao && teste != "" {
		return strings.TrimRight(teste, "/")
	}
	return padrao
}
