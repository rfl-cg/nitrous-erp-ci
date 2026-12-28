package integracoes

import (
	"context"
	"errors"
	"time"

	"nitrous/api/internal/platform/segredo"
)

// Credenciais são os valores digitados ou devolvidos pelo provedor; só existem em claro dentro de uma chamada. Nunca vão a log,
// resposta, MCP, evento ou auditoria (String esconde o conteúdo se alguém imprimir sem querer).
type Credenciais map[string]string

func (Credenciais) String() string   { return "[credenciais]" }
func (Credenciais) GoString() string { return "[credenciais]" }

// Campo é um campo do formulário de chaves de um conector.
type Campo struct {
	Nome        string `json:"nome" doc:"Identificador do campo (a-z, 0-9, _)"`
	Rotulo      string `json:"rotulo"`
	Secreto     bool   `json:"secreto" doc:"Campo de senha ou chave: a tela nunca o exibe novamente (apenas os 4 últimos caracteres)"`
	Obrigatorio bool   `json:"obrigatorio"`
	Ajuda       string `json:"ajuda,omitempty"`
}

// Teste é o que o provedor devolve ao conferir uma credencial.
type Teste struct {
	ExtContaID string   // conta do provedor (vazio quando o provedor não tem)
	Apelido    string   // sugestão de nome da conexão
	Escopos    []string // o que a credencial permite
}

// IniciarEntrada é o pedido de autorização (OAuth).
type IniciarEntrada struct {
	Ambiente string
	Apelido  string
}

// ErrSemOAuth: o conector conecta por chaves, não por autorização no site do provedor.
var ErrSemOAuth = errors.New("este provedor conecta por chaves")

// Conector é o que cada provedor genérico implementa (Mercado Pago, Melhor Envio, Serasa…). O Mercado Livre e o Banco Inter NÃO
// são conectores daqui: têm pacote e tabelas próprios e a Central só os lê.
type Conector interface {
	// ID é o do catálogo (catalogo.go); conector sem cartão no catálogo é recusado.
	ID() string
	// Campos do formulário de chaves; vazio para quem usa só OAuth.
	Campos() []Campo
	// Iniciar devolve o endereço onde a pessoa autoriza o Nitrous (OAuth) ou ErrSemOAuth.
	Iniciar(ctx context.Context, in IniciarEntrada) (string, error)
	// Testar confere a credencial no provedor. A mensagem do erro vai à tela: em português, sem segredo.
	Testar(ctx context.Context, cred Credenciais, ambiente string) (Teste, error)
}

// Cofre cifra as credenciais com uma subchave própria («nitrous-integracoes», HKDF da chave mestra): o segredo de uma integração
// não abre o de outro uso e pode girar à parte. O dado autenticado amarra o cifrado à empresa, à conexão e ao campo.
type Cofre struct{ c *segredo.Cofre }

func NovoCofre(mestre *segredo.Cofre) (*Cofre, error) {
	k, err := mestre.Derivar(rotuloCofre)
	if err != nil {
		return nil, err
	}
	return &Cofre{c: k}, nil
}

// rotuloCofre é o rótulo da subchave das credenciais (também usado pelo registro de colunas cifradas).
const rotuloCofre = "nitrous-integracoes"

func contexto(tenant, conexao, campo string) string {
	return "integracoes|" + tenant + "|" + conexao + "|" + campo
}

func (v *Cofre) selar(tenant, conexao, campo, valor string) ([]byte, error) {
	if v == nil || v.c == nil {
		return nil, segredo.ErrNaoConfigurado
	}
	return v.c.Cifrar([]byte(valor), contexto(tenant, conexao, campo))
}

func (v *Cofre) abrir(tenant, conexao, campo string, cifrado []byte) (string, error) {
	if v == nil || v.c == nil {
		return "", segredo.ErrNaoConfigurado
	}
	b, err := v.c.Decifrar(cifrado, contexto(tenant, conexao, campo))
	return string(b), err
}

func ultimos4(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		return ""
	}
	return string(r[len(r)-4:])
}

// ConectorConfig é o conector que tem configuração por conexão (por exemplo, os serviços dos Correios que a empresa cota). A Central
// guarda o resultado em integracoes_conexoes.config (jsonb), nunca credencial; ValidarConfig devolve a forma normalizada ou o erro
// (texto para a pessoa).
type ConectorConfig interface {
	ValidarConfig(in map[string]any) (map[string]any, error)
}

// ConectorPKCE é o conector OAuth que prende o código à conexão iniciada (RFC 7636, S256): quem interceptar o código não o troca.
type ConectorPKCE interface {
	ConectorOAuth
	URLAutorizacaoPKCE(state, redirect, ambiente, desafio string) string
	TrocarCodigoPKCE(ctx context.Context, code, redirect, ambiente, verificador string) (Credenciais, time.Time, error)
}
