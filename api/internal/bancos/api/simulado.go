package api

import (
	"context"
	"crypto/tls"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Simulado é um banco em memória para desenvolvimento, CI e testes: nunca chama a rede. Só liga fora da produção
// (NITROUS_BANCOS_API_SIMULADO). O estado é compartilhado pelo processo, e os testes mexem nele com Pagar, Falhar e Extratos.
var Simulado = &estadoSimulado{cobrancas: map[string]*Cobranca{}, pix: map[string]*Pix{}, webhooks: map[string]string{}}

type estadoSimulado struct {
	mu        sync.Mutex
	cobrancas map[string]*Cobranca
	pix       map[string]*Pix
	webhooks  map[string]string
	extrato   []Lancamento
	// Falha, quando preenchida, é devolvida por toda chamada (teste de indisponibilidade).
	Falha error
	// Chamadas conta o que o banco recebeu, por operação.
	Chamadas map[string]int
	// Recusar faz o token falhar (credencial inválida).
	Recusar bool
	// TimeoutAposEmitir registra a cobrança e responde como se a rede tivesse caído (o resultado fica desconhecido para quem chamou).
	TimeoutAposEmitir bool
}

// Reiniciar limpa o estado.
func (e *estadoSimulado) Reiniciar() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cobrancas, e.pix, e.webhooks, e.extrato, e.Falha, e.Chamadas, e.Recusar, e.TimeoutAposEmitir = map[string]*Cobranca{}, map[string]*Pix{}, map[string]string{}, nil, nil, map[string]int{}, false, false
}

func (e *estadoSimulado) conta(op string) {
	if e.Chamadas == nil {
		e.Chamadas = map[string]int{}
	}
	e.Chamadas[op]++
}

// Pagar marca a cobrança como recebida com o valor informado.
func (e *estadoSimulado) Pagar(codigo string, valor decimal.Decimal, quando time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.cobrancas[codigo]; c != nil {
		c.Situacao, c.SituacaoBanco, c.ValorRecebido, c.RecebidoEm, c.OrigemRecebimento = CobRecebida, "RECEBIDO", valor, quando, "BOLETO"
	}
}

// PagarPix marca a cobrança Pix como concluída.
func (e *estadoSimulado) PagarPix(txid string, valor decimal.Decimal, quando time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.pix[txid]; p != nil {
		p.Status, p.ValorPago, p.PagoEm, p.EndToEnd = "concluida", valor, quando, "E"+strings.ReplaceAll(uuid.NewString(), "-", "")[:31]
	}
}

// DevolverPix registra uma devolução (total ou parcial) do Pix já pago.
func (e *estadoSimulado) DevolverPix(txid string, valor decimal.Decimal) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.pix[txid]; p != nil {
		p.Devolvido = p.Devolvido.Add(valor)
	}
}

// Extratos define o que o extrato do banco devolve.
func (e *estadoSimulado) Extratos(ls ...Lancamento) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.extrato = ls
}

// Codigos devolve os códigos das cobranças emitidas, na ordem de emissão (o nosso número cresce a cada uma).
func (e *estadoSimulado) Codigos() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for k := range e.cobrancas {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(e.cobrancas[a].NossoNumero, e.cobrancas[b].NossoNumero) })
	return out
}

// Situacao devolve a situação da cobrança no banco simulado.
func (e *estadoSimulado) Situacao(codigo string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.cobrancas[codigo]; c != nil {
		return c.Situacao
	}
	return ""
}

// Webhook devolve a URL registrada para o client_id.
func (e *estadoSimulado) Webhook(clientID string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.webhooks[clientID]
}

type simulado struct {
	cred   Credenciais
	e      *estadoSimulado
	codigo string
}

// NovoSimulado valida o par certificado/chave como o cliente real (o formulário se comporta igual) e devolve o banco em memória (Inter).
func NovoSimulado(c Credenciais) (Banco, error) { return NovoSimuladoDe(BancoInter, c) }

// NovoSimuladoDe é o banco em memória de um banco específico: as mesmas validações do cliente real (par certificado/chave e, no Itaú,
// agência, conta e carteira), a mesma regra do tamanho do seuNumero, e nenhuma chamada de rede.
func NovoSimuladoDe(codigo string, c Credenciais) (Banco, error) {
	if i, _ := InfoDe(codigo); !i.SemCertificado {
		if _, err := tls.X509KeyPair(c.CertPEM, c.ChavePEM); err != nil {
			return nil, fmt.Errorf("o certificado e a chave privada não formam um par válido")
		}
	}
	if err := ValidarCredenciais(codigo, c); err != nil {
		return nil, err
	}
	return &simulado{cred: c, e: Simulado, codigo: codigo}, nil
}

func (s *simulado) Codigo() string { return s.codigo }

func (s *simulado) entrar(op string) error {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	s.e.conta(op)
	if s.e.Falha != nil {
		return s.e.Falha
	}
	if s.e.Recusar {
		return &ErroBanco{Status: 401, Mensagem: "credenciais recusadas"}
	}
	return nil
}

func (s *simulado) Testar(context.Context) error { return s.entrar("testar") }

func (s *simulado) EmitirCobranca(_ context.Context, p CobrancaPedido) (string, error) {
	if err := s.entrar("emitir"); err != nil {
		return "", err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	cod := uuid.NewString()
	n := len(s.e.cobrancas) + 1
	s.e.cobrancas[cod] = &Cobranca{Codigo: cod, SeuNumero: SeuNumeroDoBanco(s.codigo, p.SeuNumero), Situacao: CobAReceber, SituacaoBanco: "A_RECEBER", ValorNominal: p.Valor, Vencimento: p.Vencimento,
		NossoNumero: fmt.Sprintf("%011d", 100000+n), CodigoBarras: fmt.Sprintf("07791%039d", n), LinhaDigitavel: fmt.Sprintf("07791.00000 %05d.000000 00000.000000 1 %014d", n, p.Valor.Shift(2).IntPart()),
		TxID: strings.ReplaceAll(cod, "-", "")[:32], PixCopiaECola: "00020126SIMULADO" + cod}
	if s.e.TimeoutAposEmitir {
		return "", fmt.Errorf("%w: falha de conexão com o banco", ErrIndisponivel)
	}
	return cod, nil
}

// BuscarCobranca acha a cobrança pelo seuNumero.
func (s *simulado) BuscarCobranca(_ context.Context, seuNumero string, _, _ time.Time) (string, error) {
	if err := s.entrar("buscar"); err != nil {
		return "", err
	}
	if i, ok := InfoDe(s.codigo); ok && i.SemBusca { // como o banco real: sem busca por referência, nada é achado
		return "", nil
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	for cod, c := range s.e.cobrancas {
		if c.SeuNumero == SeuNumeroDoBanco(s.codigo, seuNumero) {
			return cod, nil
		}
	}
	return "", nil
}

// Emitida entrega ao teste uma cobrança como se o banco a tivesse registrado sem que o Nitrous soubesse (queda no meio da emissão).
func (e *estadoSimulado) Emitida(seuNumero string, valor decimal.Decimal, venc time.Time) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	cod := uuid.NewString()
	n := len(e.cobrancas) + 1
	e.cobrancas[cod] = &Cobranca{Codigo: cod, SeuNumero: seuNumero, Situacao: CobAReceber, SituacaoBanco: "A_RECEBER", ValorNominal: valor, Vencimento: venc,
		NossoNumero: fmt.Sprintf("%011d", 100000+n), CodigoBarras: fmt.Sprintf("07791%039d", n), LinhaDigitavel: fmt.Sprintf("07791.00000 %05d.000000 00000.000000 1 %014d", n, valor.Shift(2).IntPart()),
		TxID: strings.ReplaceAll(cod, "-", "")[:32], PixCopiaECola: "00020126SIMULADO" + cod}
	return cod
}

func (s *simulado) ConsultarCobranca(_ context.Context, codigo string) (Cobranca, error) {
	if err := s.entrar("consultar"); err != nil {
		return Cobranca{}, err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	c := s.e.cobrancas[codigo]
	if c == nil {
		return Cobranca{}, &ErroBanco{Status: 404, Mensagem: "cobrança não encontrada"}
	}
	return *c, nil
}

func (s *simulado) CancelarCobranca(_ context.Context, codigo, _ string) error {
	if err := s.entrar("cancelar"); err != nil {
		return err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	c := s.e.cobrancas[codigo]
	if c == nil {
		return &ErroBanco{Status: 404, Mensagem: "cobrança não encontrada"}
	}
	if c.Situacao == CobRecebida {
		return &ErroBanco{Status: 400, Mensagem: "a cobrança já foi paga"}
	}
	c.Situacao, c.SituacaoBanco = CobCancelada, "CANCELADO"
	return nil
}

func (s *simulado) PDFCobranca(_ context.Context, codigo string) ([]byte, error) {
	if err := s.entrar("pdf"); err != nil {
		return nil, err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	if s.e.cobrancas[codigo] == nil {
		return nil, &ErroBanco{Status: 404, Mensagem: "cobrança não encontrada"}
	}
	return []byte("%PDF-1.4\n% boleto simulado " + codigo + "\n%%EOF\n"), nil
}

func (s *simulado) CriarPix(_ context.Context, p PixPedido) (Pix, error) {
	if err := s.entrar("pix"); err != nil {
		return Pix{}, err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	x := &Pix{TxID: p.TxID, Status: "ativa", CopiaECola: "00020126PIXSIMULADO" + p.TxID, Valor: p.Valor}
	s.e.pix[p.TxID] = x
	return *x, nil
}

func (s *simulado) ConsultarPix(_ context.Context, txid string) (Pix, error) {
	if err := s.entrar("consultar_pix"); err != nil {
		return Pix{}, err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	x := s.e.pix[txid]
	if x == nil {
		return Pix{}, &ErroBanco{Status: 404, Mensagem: "cobrança Pix não encontrada"}
	}
	return *x, nil
}

func (s *simulado) Extrato(_ context.Context, de, ate time.Time) (Extrato, error) {
	if err := s.entrar("extrato"); err != nil {
		return Extrato{}, err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	var out Extrato
	for _, l := range s.e.extrato {
		if !l.Data.Before(de) && !l.Data.After(ate) {
			out.Lancamentos = append(out.Lancamentos, l)
		}
	}
	return out, nil
}

func (s *simulado) RegistrarWebhook(_ context.Context, url, _ string) error {
	if err := s.entrar("webhook"); err != nil {
		return err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	s.e.webhooks[s.cred.ClientID] = url
	return nil
}

func (s *simulado) ConsultarWebhook(context.Context) (string, error) {
	if err := s.entrar("consultar_webhook"); err != nil {
		return "", err
	}
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	return s.e.webhooks[s.cred.ClientID], nil
}
