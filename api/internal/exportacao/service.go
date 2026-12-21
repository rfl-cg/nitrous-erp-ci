// Package exportacao exporta todos os dados da empresa (EXP-01: portabilidade e garantia de saída). Quem administra a empresa, logado e com
// a senha reconfirmada (e o código de duas etapas, se ligado), pede a exportação: um trabalho em segundo plano monta um ZIP, guardado
// por 7 dias, com um CSV por assunto (cadastros, itens, pedidos, financeiro, estoque), os XML das notas, os anexos e um LEIAME com o
// dicionário das colunas. O pedido avisa no sino e por e-mail (sem o arquivo: o download é só pelo sistema, logado).
//
// Não há ferramenta MCP: o dado é sensível, e agente de IA ou chave de API não exportam a empresa. Nenhum segredo (senha, chave de API,
// certificado, token) entra no pacote: as colunas são uma lista explícita e passam por segredo.Sensivel.
package exportacao

import (
	"context"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
)

const (
	// Validade é por quanto tempo o ZIP pronto pode ser baixado.
	Validade = 7 * 24 * time.Hour
	// Intervalo é o tempo mínimo entre dois pedidos da mesma empresa (um por dia).
	Intervalo = 24 * time.Hour
	// TetoPadrao é o teto de um ZIP (1 GB): acima disso a exportação falha com uma mensagem, em vez de encher o disco.
	TetoPadrao int64 = 1 << 30
	// GlobalPadrao é o máximo de ZIP guardados ao mesmo tempo, somando todas as empresas (10 GB).
	GlobalPadrao int64 = 10 << 30
	// FolgaDisco é o espaço livre que sobra no disco além do dobro do teto (o ZIP temporário e o guardado) antes de começar.
	FolgaDisco int64 = 20 << 30
	// ValidadeLinkDownload é por quanto tempo vale o link de uso único que a reconfirmação gera.
	ValidadeLinkDownload = 2 * time.Minute
	// maxGerando: uma montagem que começou há mais que isso é dada como morta (a API reiniciou no meio).
	maxGerando = time.Hour
)

// Situação de uma exportação.
const (
	StatusGerando  = "gerando"
	StatusPronta   = "pronta"
	StatusFalhou   = "falhou"
	StatusExpirada = "expirada"
)

// Identidade reconfirma quem pede (senha atual e, se ligado, o código de duas etapas). É o iam.Service.
type Identidade interface {
	ConfirmarIdentidade(ctx context.Context, senha, codigo, metodo string) error
}

// Opcoes são os limites e as pastas da exportação (vêm do ambiente; zero = padrão).
type Opcoes struct {
	Teto    int64  // NITROUS_EXPORTACAO_TETO_GB: tamanho máximo de um ZIP
	Global  int64  // NITROUS_EXPORTACAO_GLOBAL_GB: máximo de ZIP guardados somando as empresas
	TmpDir  string // pasta própria dos ZIP em montagem (varrida na subida); vazio = a pasta temporária do sistema
	Segredo string // assina o link de download de uso único
}

type Service struct {
	db        *db.DB
	st        storage.Storage
	mail      pmail.Sender
	ident     Identidade
	cad       *cadastros.Service
	itens     *itens.Service
	appURL    string // endereço do app: o e-mail aponta para a tela de segurança
	agora     func() time.Time
	limite    int64
	global    int64
	tmpDir    string
	segredo   string
	livre     func(dir string) (int64, error) // espaço livre do disco da pasta temporária
	folga     int64
	vagas     chan struct{} // uma montagem por vez na API
	jobs      sync.WaitGroup
	entidades []entidade
}

func New(d *db.DB, st storage.Storage, m pmail.Sender, ident Identidade, cad *cadastros.Service, it *itens.Service, appURL string, o Opcoes) *Service {
	if o.Teto <= 0 {
		o.Teto = TetoPadrao
	}
	if o.Global <= 0 {
		o.Global = GlobalPadrao
	}
	return &Service{db: d, st: st, mail: m, ident: ident, cad: cad, itens: it, appURL: strings.TrimRight(appURL, "/"), agora: time.Now, limite: o.Teto, global: o.Global,
		tmpDir: o.TmpDir, segredo: o.Segredo, livre: espacoLivre, folga: FolgaDisco, vagas: make(chan struct{}, 1), entidades: entidadesDaEmpresa()}
}

// LimitarTamanho troca o teto do ZIP (os testes usam). n <= 0 mantém o atual.
func (s *Service) LimitarTamanho(n int64) {
	if n > 0 {
		s.limite = n
	}
}

// LimitarGlobal troca o teto dos ZIP guardados somando as empresas (os testes usam).
func (s *Service) LimitarGlobal(n int64) {
	if n > 0 {
		s.global = n
	}
}

// SimularEspaco troca a leitura do espaço livre do disco e a folga exigida (os testes usam).
func (s *Service) SimularEspaco(livre func(string) (int64, error), folga int64) {
	s.livre, s.folga = livre, folga
}
