// Package entradaxml é a entrada de XML de compras por e-mail (CON-10): cada empresa tem um endereço próprio
// (xml-<código>@entrada.<domínio>); o Cloudflare Email Routing entrega a mensagem a um Worker (deploy/cloudflare-email-worker),
// que a repassa assinada a POST /v1/entrada/xml. Cada anexo .xml ou .zip passa pelos MESMOS importadores da tela de Notas de
// compras (fiscal/notas.ImportarNotasCompras e fiscal/notasservico.ImportarXMLNFSe, idempotentes pela chave de acesso).
package entradaxml

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/entradaassinada"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	permImportar = "fiscal.compras.importar"
	permVer      = "fiscal.compras.ver"

	// DominioPadrao é o domínio do endereço quando NITROUS_ENTRADA_XML_DOMINIO não está definido.
	DominioPadrao = "entrada.nitrouserp.com"

	maxRemetentes = 100
)

// Config é o que a entrada precisa de fora: o segredo do HMAC (do arquivo 0600) e o domínio do endereço.
type Config struct {
	Segredo []byte
	Dominio string
}

type Service struct {
	db    *db.DB
	notas *notas.Service
	nfse  *notasservico.Service
	cfg   Config
	agora func() time.Time

	maxPendentes int
	maxBytes     int64

	porIP     *limite.Limitador // tentativas por IP (inclusive as de código errado)
	porCodigo *limite.Limitador // e-mails por endereço

	corpos limite.Semaforo // corpos de até 56 MiB na memória ao mesmo tempo (a assinatura só se confere depois de ler)
}

func New(d *db.DB, n *notas.Service, ns *notasservico.Service, cfg Config) *Service {
	if cfg.Dominio == "" {
		cfg.Dominio = DominioPadrao
	}
	return &Service{db: d, notas: n, nfse: ns, cfg: cfg, agora: time.Now, maxPendentes: MaxPendentes, maxBytes: MaxBytesPendentes,
		porIP:     limite.NovoLimitador(120, time.Minute),
		porCodigo: limite.NovoLimitador(60, time.Hour), corpos: limite.NovoSemaforo(entradaassinada.CorposSimultaneos)}
}

// Ativo diz se a rota pública está ligada (sem segredo ela responde 404).
func (s *Service) Ativo() bool { return len(s.cfg.Segredo) > 0 }

// ComTetos troca os tetos do que espera conferência (testes).
func (s *Service) ComTetos(mensagens int, bytes int64) { s.maxPendentes, s.maxBytes = mensagens, bytes }

// Agora troca o relógio (testes).
func (s *Service) Agora(f func() time.Time) { s.agora = f }

// ---------- Tipos ----------

type EntradaXMLEndereco struct {
	ID                   uuid.UUID `json:"id"`
	Endereco             string    `json:"endereco" doc:"O endereço completo para encaminhar os XMLs"`
	LojaID               uuid.UUID `json:"loja_id" doc:"Loja em que as notas entram"`
	RemetentesConfiaveis []string  `json:"remetentes_confiaveis" doc:"E-mails ou @domínios. Vazio: todo e-mail aguarda a sua conferência; apenas remetentes da lista importam diretamente (e só NF-e autorizada, sem falha de DMARC)"`
	CriadoEm             time.Time `json:"criado_em"`
}

type EntradaXMLConfig struct {
	Ativo    bool                `json:"ativo" doc:"A entrada por e-mail está ativada neste servidor; desativada, não há o que gerar"`
	Endereco *EntradaXMLEndereco `json:"endereco" doc:"Nulo enquanto a empresa não gerou o endereço"`
}

type EntradaXMLDetalhe struct {
	Arquivo  string `json:"arquivo"`
	Status   string `json:"status" enum:"importada,duplicada,erro,nao_suportado,ignorado"`
	Tipo     string `json:"tipo" enum:"nfe,nfse,cte,outro"`
	Mensagem string `json:"mensagem"`
}

type EntradaXMLMensagem struct {
	ID                 uuid.UUID           `json:"id"`
	RecebidaEm         time.Time           `json:"recebida_em"`
	RemetenteMascarado string              `json:"remetente_mascarado"`
	Assunto            string              `json:"assunto"`
	Estado             string              `json:"estado" enum:"importada,parcial,erro,aguardando_confirmacao,descartada"`
	Arquivos           int                 `json:"arquivos"`
	Importadas         int                 `json:"importadas"`
	Duplicadas         int                 `json:"duplicadas"`
	Erros              int                 `json:"erros"`
	NaoSuportados      int                 `json:"nao_suportados"`
	Detalhes           []EntradaXMLDetalhe `json:"detalhes"`
}

type EntradaXMLPagina struct {
	Items   []EntradaXMLMensagem `json:"items"`
	Total   int                  `json:"total"`
	Page    int                  `json:"page"`
	PerPage int                  `json:"per_page"`
}

// ---------- Endereço ----------

// novoCodigo devolve 16 letras do alfabeto base32 minúsculo (80 bits).
func novoCodigo() string { return token.Codigo(16, "abcdefghijklmnopqrstuvwxyz234567") }

func (s *Service) enderecoCompleto(codigo string) string {
	return "xml-" + codigo + "@" + s.cfg.Dominio
}

func quem(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return p, apperr.Unauthorized("Sessão não encontrada.")
	}
	return p, nil
}

// Consultar devolve o endereço ativo da empresa (nulo se ainda não foi gerado).
func (s *Service) Consultar(ctx context.Context) (EntradaXMLConfig, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return EntradaXMLConfig{}, err
	}
	out := EntradaXMLConfig{Ativo: s.Ativo()}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e EntradaXMLEndereco
		var codigo string
		err := tx.QueryRow(ctx, `SELECT id, codigo, loja_id, remetentes_confiaveis, criado_em FROM entrada_xml_enderecos WHERE ativo`).
			Scan(&e.ID, &codigo, &e.LojaID, &e.RemetentesConfiaveis, &e.CriadoEm)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		e.Endereco = s.enderecoCompleto(codigo)
		out.Endereco = &e
		return nil
	})
	return out, err
}

// Gerar cria o endereço da empresa ou, se já existe, gira o código: o antigo deixa de valer na hora e o novo herda a lista de
// remetentes. A loja é a loja atual de quem pede.
func (s *Service) Gerar(ctx context.Context) (EntradaXMLConfig, error) {
	if err := perms.Require(ctx, permImportar); err != nil {
		return EntradaXMLConfig{}, err
	}
	if !s.Ativo() {
		return EntradaXMLConfig{}, apperr.Conflict("A entrada de XML por e-mail não está ativada neste servidor.")
	}
	p, err := quem(ctx)
	if err != nil {
		return EntradaXMLConfig{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lista []string
		var antigo, loja uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE entrada_xml_enderecos SET ativo = false, desativado_em = now() WHERE ativo RETURNING id, loja_id, remetentes_confiaveis`).Scan(&antigo, &loja, &lista)
		acao := "rotacionado"
		if err == pgx.ErrNoRows {
			lista, acao = []string{}, "gerado"
		} else if err != nil {
			return err
		} else if err := perms.RequireLoja(ctx, tx, loja); err != nil { // o endereço de outra loja não se gira (desfaz a transação)
			return err
		}
		codigo := novoCodigo()
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO entrada_xml_enderecos (id, tenant_id, loja_id, codigo, remetentes_confiaveis, criado_por) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
			id, p.LojaID, codigo, lista, num.UUIDOuNil(p.AtorID())); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "entrada_xml_endereco", id, acao, nil)
	})
	if err != nil {
		return EntradaXMLConfig{}, err
	}
	return s.Consultar(ctx)
}

// NormalizarRemetentes limpa a lista: minúsculas, sem repetição, só e-mail válido ou @domínio.
func NormalizarRemetentes(in []string) ([]string, error) {
	out := []string{}
	for _, r := range in {
		r = strings.ToLower(strings.TrimSpace(r))
		if r == "" {
			continue
		}
		if strings.HasPrefix(r, "@") {
			if len(r) < 4 || !strings.Contains(r, ".") || strings.ContainsAny(r[1:], "@ <>,;") {
				return nil, apperr.InvalidMsg("Domínio inválido: " + r + ". Use @empresa.com.br.")
			}
		} else {
			if !texto.EmailValido(r) {
				return nil, apperr.InvalidMsg("E-mail inválido: " + r + ".")
			}
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if len(out) > maxRemetentes {
		return nil, apperr.InvalidMsg("A lista aceita até 100 remetentes.")
	}
	return out, nil
}

// DefinirRemetentes grava a lista de remetentes confiáveis do endereço ativo.
func (s *Service) DefinirRemetentes(ctx context.Context, lista []string) (EntradaXMLConfig, error) {
	if err := perms.Require(ctx, permImportar); err != nil {
		return EntradaXMLConfig{}, err
	}
	lista, err := NormalizarRemetentes(lista)
	if err != nil {
		return EntradaXMLConfig{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id, loja uuid.UUID
		if err := tx.QueryRow(ctx, `UPDATE entrada_xml_enderecos SET remetentes_confiaveis = $1 WHERE ativo RETURNING id, loja_id`, lista).Scan(&id, &loja); err == pgx.ErrNoRows {
			return apperr.InvalidMsg("Gere o endereço antes de definir os remetentes.")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil { // a lista do endereço de outra loja não se muda (desfaz a transação)
			return err
		}
		return audit.Log(ctx, tx, "entrada_xml_endereco", id, "remetentes", map[string]any{"quantidade": len(lista)})
	})
	if err != nil {
		return EntradaXMLConfig{}, err
	}
	return s.Consultar(ctx)
}

// enderecoPuro tira o nome de «Nome <a@b>» e devolve o endereço em minúsculas.
func enderecoPuro(s string) string {
	e, _ := texto.EnderecoEmail(s)
	return texto.NormalizarEmail(e)
}

// remetenteConfiavel: lista vazia não confia em ninguém (tudo espera conferência); com lista, o e-mail ou o domínio precisa estar nela.
func remetenteConfiavel(lista []string, de string) bool {
	if len(lista) == 0 {
		return false
	}
	de = enderecoPuro(de)
	_, dominio, ok := strings.Cut(de, "@")
	if !ok {
		return false
	}
	return slices.Contains(lista, de) || slices.Contains(lista, "@"+dominio)
}

// MascararRemetente esconde o miolo do e-mail: «ma***@forn***.com.br».
func MascararRemetente(de string) string {
	de = enderecoPuro(de)
	local, dominio, ok := strings.Cut(de, "@")
	if !ok || local == "" || dominio == "" {
		return "***"
	}
	corta := func(s string, n int) string {
		r := []rune(s)
		if len(r) > n {
			r = r[:n]
		}
		return string(r) + "***"
	}
	nome, sufixo, _ := strings.Cut(dominio, ".")
	if sufixo != "" {
		sufixo = "." + sufixo
	}
	return corta(local, 2) + "@" + corta(nome, 3) + sufixo
}
