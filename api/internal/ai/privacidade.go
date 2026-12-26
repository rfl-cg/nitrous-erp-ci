package ai

import (
	"regexp"
	"strings"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/observ"
)

// Dados pessoais e de acesso nunca vão para o provedor de IA (regra do LX-15, FIN-02): chave/id interno, e-mail, CNPJ, CPF, telefone e
// conta bancária saem do texto antes da chamada e viram um marcador. O NOME que a pessoa escreveu (fornecedor, cliente, loja) fica, porque
// o servidor precisa dele para achar o cadastro: a tela avisa isso. Valores em reais, datas e «loja 2» passam intactos.
//
// A base é a lista única de dados pessoais do projeto (observ.RedigirPII, DUP-111: e-mail, CNPJ, CPF, telefone com DDD, segredos, IP);
// aqui entra só o que é específico de uma frase escrita à mão: chave interna, CPF com espaço, telefone sem DDD depois de «tel/zap» e conta bancária.
var (
	// Cada componente do nome JSON pode identificar um dado pessoal.
	campoPessoal  = regexp.MustCompile(`(?i)(?:^|_)(?:cpf|cnpj|telefone|telefones|celular|email|emails|endereco|enderecos|logradouro|bairro|cep|complemento|documento|whatsapp|endereços|endereço)(?:_|$)`)
	indicador     = regexp.MustCompile(`(?i)^(?:emails_enviados$|numero_documento$|(?:tem|sem|total|pedir)_)`)
	reUUIDPessoal = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	// CPF com espaço entre os grupos (o da lista única exige ponto, traço ou nada)
	reCPFPessoal = regexp.MustCompile(`\b\d{3}[.\s]?\d{3}[.\s]?\d{3}[-\s]?\d{2}\b`)
	// telefone com palavra-chave («tel 3333-4444», «zap: 98765 4321»): vale até com 8 ou 9 dígitos, sem DDD
	reTelChave = regexp.MustCompile(`(?i)\b(fone|telefone|tel|zap|zapzap|whatsapp|whats|celular|cel)\b(\s*[:.\-]?\s*)(\+?\(?\d[\d\s().\-]{6,}\d)`)
	// telefone com DDD ou +55 em formato solto: 10 dígitos ou mais com separadores comuns
	reTelPessoal = regexp.MustCompile(`\+?\(?\d[\d\s().-]{8,}\d`)
	// conta e agência bancária: «conta 12345-6», «ag. 1234», «c/c 0012345»
	reContaChave = regexp.MustCompile(`(?i)\b(conta|c/c|cc|agencia|agência|ag)\b(\.?\s*(?:n[ºo°]\.?\s*)?)(\d[\d.\-/]{2,}\d|\d{4,})`)
)

// marcaIA é o marcador que cada tipo da lista única recebe no texto que vai à IA.
func marcaIA(tipo string) string {
	switch tipo {
	case "email":
		return "[e-mail]"
	case "cpf", "cnpj":
		return "[documento]"
	case "telefone":
		return "[telefone]"
	}
	return "[" + tipo + "]"
}

// Identificador contínuo (EAN ou instante em ms). Um telefone brasileiro
// desse tamanho começa pelo DDI 55.
func identificadorLongo(s string) bool {
	return br.DigitosExatos(s, 13) && !strings.HasPrefix(s, "55")
}

// RemoverDadosPessoais troca chave interna, e-mail, CNPJ, CPF, telefone e conta bancária por marcadores. A ordem importa:
// a chave (UUID) vem antes de tudo (os dígitos dela parecem outra coisa), e o CPF antes do telefone solto.
func RemoverDadosPessoais(s string) string {
	s = reUUIDPessoal.ReplaceAllString(s, "[chave]")
	s = observ.RedigirPII(s, marcaIA)
	s = reCPFPessoal.ReplaceAllString(s, "[documento]")
	s = reTelChave.ReplaceAllStringFunc(s, func(m string) string {
		p := reTelChave.FindStringSubmatch(m)
		if len(br.Digits(p[3])) < 8 || (p[2] == "." && identificadorLongo(p[3])) {
			return m
		}
		return p[1] + p[2] + "[telefone]"
	})
	s = reTelPessoal.ReplaceAllStringFunc(s, func(m string) string {
		// Um código numérico pode anteceder o identificador no nome.
		prefixo, sufixo, ponto := strings.Cut(m, ".")
		if identificadorLongo(m) || (ponto && len(prefixo) <= 4 && br.SoDigitos(prefixo) && identificadorLongo(sufixo)) {
			return m
		}
		if len(br.Digits(m)) < 10 {
			return m
		}
		return "[telefone]"
	})
	s = reContaChave.ReplaceAllString(s, "$1$2[conta]")
	return strings.TrimSpace(s)
}
