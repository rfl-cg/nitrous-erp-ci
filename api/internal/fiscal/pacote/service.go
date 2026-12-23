// Package pacote monta o «pacote do contador» (YT-05): um ZIP com os XML das notas emitidas (NF-e, NFC-e e NFS-e) e
// recebidas de um mês e de uma ou mais lojas, com os XML dos eventos (cancelamentos, cartas de correção, inutilizações)
// e um resumo em CSV e PDF. O pacote pode ser baixado, enviado por e-mail ao contador (anexo ou, acima de 20 MB, um link
// que vale 30 dias) ou mandado sozinho, todo mês, por uma rotina em segundo plano. Cada pacote fica no histórico por 12 meses.
//
// HTTP (Huma) e MCP chamam o mesmo service. A permissão é uma só: fiscal.pacote_contador.
package pacote

import (
	"nitrous/api/internal/platform/br"
	psegredo "nitrous/api/internal/platform/segredo"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
)

const (
	// Permissao é a única permissão do pacote do contador: gerar, enviar, configurar o envio automático e ver o histórico.
	Permissao = "fiscal.pacote_contador"

	// LimiteAnexo é o tamanho do ZIP acima do qual o e-mail leva um link no lugar do anexo.
	LimiteAnexo = 20 << 20
	// ValidadeLink é por quanto tempo o link do e-mail baixa o ZIP.
	ValidadeLink = 30 * 24 * time.Hour
	// MesesGuarda é por quanto tempo o histórico e o ZIP ficam guardados.
	MesesGuarda = 12
	// maxBytesZIP limita o ZIP montado em memória.
	maxBytesZIP = 250 << 20
)

// Como o pacote saiu.
const (
	ComoBaixado    = "baixado"
	ComoEmail      = "email"
	ComoAutomatico = "automatico"
)

// Situação da geração.
const (
	StatusGerando = "gerando"
	StatusPronto  = "pronto"
	StatusFalhou  = "falhou"
)

type Service struct {
	db        *db.DB
	st        storage.Storage
	mail      pmail.Sender
	segredo   string              // assina o link de download do e-mail
	assin     *psegredo.Assinador // chave do link (SEG-18): subchave do segredo, com a antiga na janela
	publicURL string              // endereço público da API: o link do e-mail aponta para ele
	agora     func() time.Time
	vagas     chan struct{} // no máximo duas montagens ao mesmo tempo na API: o ZIP é montado em memória
}

func New(d *db.DB, st storage.Storage, m pmail.Sender, segredo, publicURL string) *Service {
	return &Service{db: d, st: st, mail: m, segredo: segredo, assin: psegredo.NovoAssinador([]byte(segredo), "nitrous-pacote-contador", []byte("pacote-contador:"+segredo)), publicURL: strings.TrimRight(publicURL, "/"), agora: time.Now, vagas: make(chan struct{}, 2)}
}

var brt = br.Local()

// Conteudo diz o que vai no pacote. Os eventos (cancelamento, carta de correção, inutilização) seguem o tipo da nota.
type Conteudo struct {
	NFe       bool `json:"nfe" doc:"NF-e emitidas, com os eventos delas"`
	NFCe      bool `json:"nfce" doc:"NFC-e emitidas, com os eventos delas"`
	NFSe      bool `json:"nfse" doc:"NFS-e emitidas, com o cancelamento"`
	Recebidas bool `json:"recebidas" doc:"NF-e recebidas (notas de compras)"`
	ResumoPDF bool `json:"resumo_pdf"`
	ResumoCSV bool `json:"resumo_csv"`
}

// Tudo é o conteúdo padrão.
func Tudo() Conteudo {
	return Conteudo{NFe: true, NFCe: true, NFSe: true, Recebidas: true, ResumoPDF: true, ResumoCSV: true}
}

func (c Conteudo) algumDocumento() bool { return c.NFe || c.NFCe || c.NFSe || c.Recebidas }

func (c Conteudo) valido() error {
	if !c.algumDocumento() && !c.ResumoPDF && !c.ResumoCSV {
		return apperr.Invalid(map[string]string{"conteudo": "Escolha o que vai no pacote."})
	}
	return nil
}

func (c Conteudo) modelos() []int16 {
	var m []int16
	if c.NFe {
		m = append(m, 55)
	}
	if c.NFCe {
		m = append(m, 65)
	}
	return m
}

// conteudoOu devolve o conteúdo pedido, ou tudo quando não veio.
func conteudoOu(c *Conteudo) Conteudo {
	if c == nil {
		return Tudo()
	}
	return *c
}

const msgEmail = "Informe um e-mail completo, como nome@empresa.com.br."

// parseMes lê «AAAA-MM» e devolve o dia 1 do mês, no fuso de Brasília. Não aceita mês futuro.
func (s *Service) parseMes(v string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01", strings.TrimSpace(v), brt)
	if err != nil {
		return time.Time{}, apperr.Invalid(map[string]string{"mes": "Informe o mês no formato AAAA-MM."})
	}
	agora := s.agora().In(brt)
	if t.After(br.InicioMesEm(agora, brt)) {
		return time.Time{}, apperr.Invalid(map[string]string{"mes": "Escolha um mês que já começou."})
	}
	return t, nil
}

func nomeMes(t time.Time) string {
	meses := []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
	return meses[int(t.Month())-1] + " de " + t.Format("2006")
}

func uuidsOuNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// AssinaturaLegada liga ou desliga a janela em que o link assinado com a chave antiga (antes da SEG-18) ainda vale
// (NITROUS_ASSINATURA_LEGADA). Nasce ligada.
func (s *Service) AssinaturaLegada(sim bool) { s.assin.AceitarLegado(sim) }
