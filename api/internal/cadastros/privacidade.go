package cadastros

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

// CAD-02: direitos do titular (LGPD): relatório de dados e anonimização.

// PermPrivacidade é a permissão dos direitos do titular.
const PermPrivacidade = "cadastros.privacidade"

// PrazoTitularDias é o prazo para atender o titular (LGPD, art. 19, II: 15 dias para a declaração completa).
const PrazoTitularDias = 15

// PrivacidadeEntrada diz quem pediu e quando; o prazo de 15 dias conta da data do pedido do titular.
type PrivacidadeEntrada struct {
	Formato      string `json:"formato,omitempty" required:"false" enum:"pdf,json" doc:"Só no relatório (padrão pdf)"`
	Solicitante  string `json:"solicitante,omitempty" required:"false" maxLength:"200" doc:"Como o titular pediu (ex.: «por e-mail», «no balcão»). Não informe dados pessoais: o registro não pode ser alterado"`
	SolicitadaEm string `json:"solicitada_em,omitempty" required:"false" doc:"Dia em que o titular pediu (AAAA-MM-DD; padrão hoje). O prazo é de 15 dias dessa data"`
}

// AnonimizarEntrada pede a anonimização; «confirmacao» tem de ser «ANONIMIZAR <código do cadastro>».
type AnonimizarEntrada struct {
	PrivacidadeEntrada
	Confirmacao string `json:"confirmacao" doc:"Digite ANONIMIZAR seguido do código do cadastro (ex.: ANONIMIZAR 12). Não tem desfazer"`
}

// SecaoTitular é um assunto do relatório (pedidos, contas, mensagens, consentimentos…).
type SecaoTitular struct {
	Chave      string           `json:"chave"`
	Rotulo     string           `json:"rotulo"`
	Quantidade int              `json:"quantidade"`
	Registros  []map[string]any `json:"registros,omitempty" required:"false" doc:"Até 500 linhas; quando só há contagem, vem vazio"`
}

// RelatorioTitular é tudo o que a empresa guarda sobre a pessoa.
type RelatorioTitular struct {
	SolicitacaoID uuid.UUID      `json:"solicitacao_id"`
	GeradoEm      time.Time      `json:"gerado_em"`
	Empresa       string         `json:"empresa"`
	PrazoEm       string         `json:"prazo_em"`
	Titular       Pessoa         `json:"titular"`
	Secoes        []SecaoTitular `json:"secoes"`
	Aviso         string         `json:"aviso"`
	NaoIncluido   []string       `json:"nao_incluido" doc:"Dados não incluídos no relatório e o motivo"`
}

// AnonimizarResultado diz o que aconteceu: «anonimizado» ou «recusado_bloqueado» (só o marketing foi bloqueado).
type AnonimizarResultado struct {
	SolicitacaoID uuid.UUID      `json:"solicitacao_id"`
	Resultado     string         `json:"resultado" enum:"anonimizado,anonimizado_parcial,recusado_bloqueado" doc:"anonimizado_parcial: ainda há guarda fiscal de 5 anos; é mantido apenas o mínimo exigido pela nota, e «completa_em» diz quando é possível anonimizar definitivamente"`
	CompletaEm    string         `json:"completa_em,omitempty" required:"false" doc:"Dia a partir do qual a anonimização completa é possível (só em anonimizado_parcial)"`
	Motivos       []string       `json:"motivos,omitempty" required:"false" doc:"Por que não anonimizou (nota fiscal emitida ou conta em aberto)"`
	Linhas        map[string]int `json:"linhas,omitempty" required:"false" doc:"Linhas tocadas em cada tabela"`
	Cadastro      Pessoa         `json:"cadastro"`
}

// Solicitacao é um pedido do titular já atendido.
type Solicitacao struct {
	ID           uuid.UUID       `json:"id"`
	Tipo         string          `json:"tipo" enum:"relatorio,anonimizacao"`
	Papel        string          `json:"papel"`
	PessoaID     uuid.UUID       `json:"pessoa_id"`
	PessoaCodigo int64           `json:"pessoa_codigo"`
	PessoaNome   string          `json:"pessoa_nome"`
	Formato      string          `json:"formato"`
	Solicitante  string          `json:"solicitante"`
	SolicitadaEm string          `json:"solicitada_em"`
	PrazoEm      string          `json:"prazo_em"`
	Resultado    string          `json:"resultado" enum:"relatorio_gerado,anonimizado,anonimizado_parcial,recusado_bloqueado"`
	CompletaEm   string          `json:"completa_em,omitempty" required:"false"`
	Motivo       string          `json:"motivo"`
	Resumo       json.RawMessage `json:"resumo" type:"object"`
	PorNome      string          `json:"por_nome"`
	Canal        string          `json:"canal"`
	AtendidaEm   time.Time       `json:"atendida_em"`
	NoPrazo      bool            `json:"no_prazo" doc:"Atendida até o prazo de 15 dias"`
}

// FiltroSolicitacoes filtra a lista de pedidos do titular.
type FiltroSolicitacoes struct {
	httpapi.ListParams
	PessoaID string `query:"pessoa_id" format:"uuid"`
	Tipo     string `query:"tipo" enum:"relatorio,anonimizacao,"`
}

// limiteRelatorios segura quem tenta baixar relatórios em série (cada um reúne o cadastro inteiro): 20 por hora e por usuário.
var limiteRelatorios = limite.NovoLimitador(20, time.Hour)

// padraoDadoPessoal pega CPF, CNPJ, telefone (8 ou mais dígitos) e e-mail: o campo «como pediu» não pode guardar dado pessoal.
var padraoDadoPessoal = regexp.MustCompile(`@|(\d[^\d]*){8,}`)

func exigePrivacidade(ctx context.Context, papel Papel, grava bool) error {
	if err := perms.Require(ctx, PermPrivacidade); err != nil {
		return err
	}
	if grava {
		if err := perms.Require(ctx, papel.perm("editar")); err != nil {
			return err
		}
	} else if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return err
	}
	// Relatório e anonimização expõem ou apagam dado pessoal: só por pessoa logada na tela, nunca por chave de API, MCP ou assistente.
	if p := authctx.Atual(ctx); p.Canal != "api" || p.Tipo != "usuario" {
		return apperr.Forbidden("Os direitos do titular só podem ser atendidos por um usuário conectado no sistema.")
	}
	return nil
}

func (in PrivacidadeEntrada) normalizar() (PrivacidadeEntrada, error) {
	in.Solicitante = strings.TrimSpace(in.Solicitante)
	if padraoDadoPessoal.MatchString(in.Solicitante) {
		return in, apperr.Invalid(map[string]string{"solicitante": "Não informe CPF, telefone nem e-mail neste campo: registre apenas como o titular fez o pedido (ex.: «por e-mail», «no balcão»)."})
	}
	if in.SolicitadaEm == "" {
		in.SolicitadaEm = br.Hoje()
	}
	d, ok := br.DataISO(in.SolicitadaEm)
	if !ok {
		return in, apperr.Invalid(map[string]string{"solicitada_em": br.MsgDataNoFormato})
	}
	if in.SolicitadaEm > br.Hoje() || d.Before(time.Now().AddDate(-5, 0, 0)) {
		return in, apperr.Invalid(map[string]string{"solicitada_em": "Informe o dia em que o titular pediu (não pode ser no futuro)."})
	}
	return in, nil
}

// registrarSolicitacao grava o pedido do titular (só inclusão) na transação da ação.
func registrarSolicitacao(ctx context.Context, tx pgx.Tx, papel Papel, p Pessoa, tipo, formato, resultado, motivo string, in PrivacidadeEntrada, resumo any, completaEm ...string) (uuid.UUID, error) {
	var completa any
	if len(completaEm) > 0 && completaEm[0] != "" {
		completa = completaEm[0]
	}
	pr := authctx.Atual(ctx)
	var por *uuid.UUID
	if pr.UserID != uuid.Nil {
		por = &pr.UserID
	}
	rj, _ := json.Marshal(resumo)
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO titular_solicitacoes (tipo, papel, pessoa_id, pessoa_codigo, formato, solicitante, solicitada_em, prazo_em, resultado, motivo, resumo, por_id, por_nome, canal, completa_em)
		VALUES ($1, $2, $3, $4, $5, $6, $7::date, $7::date + $8::int, $9, $10, $11, $12, $13, $14, $15::date) RETURNING id`,
		tipo, string(papel), p.ID, p.Codigo, formato, in.Solicitante, in.SolicitadaEm, PrazoTitularDias, resultado, motivo, rj, por, pr.Nome, pr.Canal, completa).Scan(&id)
	return id, err
}

// telefonesDe junta os telefones do cadastro (campos e contatos) já no formato do WhatsApp.
func telefonesDe(p Pessoa) []string {
	vistos := map[string]bool{}
	var out []string
	for _, v := range append([]string{p.Telefone, p.Celular}, contatosValores(p.Contatos)...) {
		if n, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, v); err == nil && !vistos[n] {
			vistos[n] = true
			out = append(out, n)
		}
	}
	return out
}

func contatosValores(cs []Contato) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Valor)
	}
	return out
}

const limiteLinhasRelatorio = 500

func secaoDoMapa(ctx context.Context, tx pgx.Tx, v VinculoPessoa, t tratamentoPrivacidade, id uuid.UUID) (SecaoTitular, error) {
	s := SecaoTitular{Chave: v.Tabela + "." + v.Coluna, Rotulo: v.Rotulo}
	// x:ok sql: tabela e coluna vêm do mapa fechado vinculosPessoa; o id vai em $1
	if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, v.Tabela, v.Coluna), id).Scan(&s.Quantidade); err != nil {
		return s, err
	}
	if t.Colunas == "" || s.Quantidade == 0 {
		return s, nil
	}
	ordem := ""
	if t.Ordem != "" {
		ordem = " ORDER BY " + t.Ordem
	}
	var raw []byte
	// x:ok sql: colunas, tabela, coluna e ordem são literais dos mapas fechados (privacidade_mapa.go e vinculosPessoa); o limite é constante inteira; o id vai em $1
	if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (SELECT %s FROM %s t WHERE t.%s = $1%s LIMIT %d) x`,
		t.Colunas, v.Tabela, v.Coluna, ordem, limiteLinhasRelatorio), id).Scan(&raw); err != nil {
		return s, fmt.Errorf("relatório de %s: %w", s.Chave, err)
	}
	return s, json.Unmarshal(raw, &s.Registros)
}

func secaoSQL(ctx context.Context, tx pgx.Tx, chave, rotulo, sql string, args ...any) (SecaoTitular, error) {
	s := SecaoTitular{Chave: chave, Rotulo: rotulo}
	var raw []byte
	// x:ok sql: o SELECT é literal escrito por quem chama (secoesDoTitular e mapas fechados); os valores vão em args
	if err := tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (`+sql+`) x`, args...).Scan(&raw); err != nil {
		return s, fmt.Errorf("relatório de %s: %w", chave, err)
	}
	if err := json.Unmarshal(raw, &s.Registros); err != nil {
		return s, err
	}
	s.Quantidade = len(s.Registros)
	return s, nil
}

// telefonesExclusivos devolve os telefones do titular (cadastro, contatos e consentimentos ligados a ele) que NÃO são de outro cadastro
// ativo: mensagens para um telefone compartilhado não pertencem só a este titular (revisão M2).
func telefonesExclusivos(ctx context.Context, tx pgx.Tx, p Pessoa) ([]string, error) {
	cand := telefonesDe(p)
	rows, err := tx.Query(ctx, `SELECT DISTINCT contato FROM msg_consentimentos WHERE pessoa_id = $1 AND canal_tipo = 'whatsapp'`, p.ID)
	if err != nil {
		return nil, err
	}
	extras, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	vistos := map[string]bool{}
	for _, c := range cand {
		vistos[c] = true
	}
	for _, c := range extras {
		if !vistos[c] {
			cand = append(cand, c)
		}
	}
	var out []string
	for _, tel := range cand {
		var dividido bool
		if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM pessoas o WHERE o.id <> $1 AND o.deleted_at IS NULL AND o.ativo
				AND (right(regexp_replace(coalesce(o.telefone, ''), '\D', '', 'g'), 10) = right($2, 10) OR right(regexp_replace(coalesce(o.celular, ''), '\D', '', 'g'), 10) = right($2, 10)))
			OR EXISTS (SELECT 1 FROM pessoa_contatos c JOIN pessoas o ON o.id = c.pessoa_id WHERE o.id <> $1 AND o.deleted_at IS NULL AND o.ativo
				AND right(regexp_replace(c.valor, '\D', '', 'g'), 10) = right($2, 10))
			OR EXISTS (SELECT 1 FROM msg_consentimentos m WHERE m.contato = $2 AND m.pessoa_id IS NOT NULL AND m.pessoa_id <> $1)`, p.ID, tel).Scan(&dividido); err != nil {
			return nil, err
		}
		if !dividido {
			out = append(out, tel)
		}
	}
	return out, nil
}

// secoesDoTitular monta o relatório: o mapa de tabelas de pessoas (CAD-01), o comprador de marketplace, o que é ligado por tipo + id e as mensagens.
func secoesDoTitular(ctx context.Context, tx pgx.Tx, papel Papel, p Pessoa) ([]SecaoTitular, error) {
	var out []SecaoTitular
	for _, v := range vinculosPessoa {
		if v.Politica == MesclaIgnorar || v.Tabela == "titular_solicitacoes" || v.Tabela == "pessoa_contatos" || v.Tabela == "pessoa_enderecos" {
			continue
		}
		s, err := secaoDoMapa(ctx, tx, v, tratamentosPrivacidade[v.Tabela+"."+v.Coluna], p.ID)
		if err != nil {
			return nil, err
		}
		if s.Quantidade > 0 {
			out = append(out, s)
		}
	}
	for _, m := range tratamentosDerivados(papel) {
		ordem := ""
		if m.Ordem != "" {
			ordem = " ORDER BY " + m.Ordem
		}
		// x:ok sql: colunas, tabela, filtro e ordem são literais das listas fechadas (privacidade_marketplace.go e privacidade_documentos.go); o id vai em $1
		s, err := secaoSQL(ctx, tx, m.Chave, m.Rotulo, fmt.Sprintf(`SELECT %s FROM %s t WHERE %s%s LIMIT %d`, m.Colunas, m.Tabela, m.Filtro, ordem, limiteLinhasRelatorio), p.ID)
		if err != nil {
			return nil, err
		}
		if s.Quantidade > 0 {
			out = append(out, s)
		}
	}
	extras := []struct{ chave, rotulo, sql string }{
		{"anexos", "Arquivos anexados", `SELECT nome, mime, tamanho, created_at FROM anexos WHERE entidade IN ($2, $2 || ':foto') AND entidade_id = $1 ORDER BY created_at DESC LIMIT 500`},
		{"anotacoes", "Anotações", `SELECT texto, ator_nome AS por, created_at FROM anotacoes WHERE entidade = $2 AND entidade_id = $1 ORDER BY created_at DESC LIMIT 500`},
		{"eventos", "Histórico de alterações do cadastro", `SELECT acao, ator_nome AS por, canal, created_at FROM audit_log WHERE entidade = $2 AND entidade_id = $1 ORDER BY created_at DESC LIMIT 500`},
	}
	for _, e := range extras {
		s, err := secaoSQL(ctx, tx, e.chave, e.rotulo, e.sql, p.ID, string(papel))
		if err != nil {
			return nil, err
		}
		if s.Quantidade > 0 {
			out = append(out, s)
		}
	}
	tels, err := telefonesExclusivos(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	s, err := secaoSQL(ctx, tx, "msg_conversa_msgs", "Mensagens das conversas (WhatsApp)", sqlRelatorioConversas, p.ID, append([]string{}, tels...))
	if err != nil {
		return nil, err
	}
	if s.Quantidade > 0 {
		out = append(out, s)
	}
	// CRM-G10: leads sem cadastro ligado, achados pelo e-mail e pelo telefone do titular
	if s, err = secaoLeadsDoTitular(ctx, tx, p, tels); err != nil {
		return nil, err
	}
	if s.Quantidade > 0 {
		out = append(out, s)
	}
	if len(tels) > 0 {
		s, err := secaoSQL(ctx, tx, "msg_outbox", "Mensagens enviadas (WhatsApp e Telegram)",
			`SELECT canal_tipo AS canal, finalidade, CASE WHEN origem = 'convite' THEN '[convite de acesso: o link de uso único não sai no relatório]' ELSE texto END AS texto, estado, criado_em
			   FROM msg_outbox WHERE destino = ANY($1) ORDER BY criado_em DESC LIMIT 500`, tels)
		if err != nil {
			return nil, err
		}
		if s.Quantidade > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

// Relatorio reúne tudo o que a empresa guarda sobre a pessoa. Um pedido do titular por dia: baixar de novo (PDF e depois JSON) reaproveita
// o pedido do dia em vez de abrir outro.
func (s *Service) Relatorio(ctx context.Context, papel Papel, id uuid.UUID, in PrivacidadeEntrada) (RelatorioTitular, error) {
	if err := exigePrivacidade(ctx, papel, false); err != nil {
		return RelatorioTitular{}, err
	}
	pr := authctx.Atual(ctx)
	if retry, ok := limiteRelatorios.Permitir(pr.TenantID.String() + ":" + pr.UserID.String()); !ok {
		return RelatorioTitular{}, apperr.TooManyRequests("Muitos relatórios de dados em pouco tempo. Tente novamente em instantes.", retry)
	}
	if in.Formato == "" {
		in.Formato = "pdf"
	}
	in, err := in.normalizar()
	if err != nil {
		return RelatorioTitular{}, err
	}
	var out RelatorioTitular
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obter(ctx, tx, papel, id, false)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&out.Empresa); err != nil {
			return err
		}
		secoes, err := secoesDoTitular(ctx, tx, papel, p)
		if err != nil {
			return err
		}
		resumo := map[string]int{}
		for _, sc := range secoes {
			resumo[sc.Chave] = sc.Quantidade
		}
		var existente uuid.UUID
		var prazo time.Time
		err = tx.QueryRow(ctx, `SELECT id, prazo_em FROM titular_solicitacoes WHERE pessoa_id = $1 AND tipo = 'relatorio'
			AND (atendida_em AT TIME ZONE 'America/Sao_Paulo')::date = (now() AT TIME ZONE 'America/Sao_Paulo')::date ORDER BY atendida_em DESC LIMIT 1`, id).Scan(&existente, &prazo)
		switch err {
		case nil:
			out.SolicitacaoID, out.PrazoEm = existente, prazo.Format("2006-01-02")
		case pgx.ErrNoRows:
			out.SolicitacaoID, err = registrarSolicitacao(ctx, tx, papel, p, "relatorio", in.Formato, "relatorio_gerado", "", in, resumo)
			if err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, string(papel), id, "relatorio_titular", map[string]any{"formato": in.Formato, "solicitacao_id": out.SolicitacaoID}); err != nil {
				return err
			}
			d, _ := br.DataISO(in.SolicitadaEm)
			out.PrazoEm = d.AddDate(0, 0, PrazoTitularDias).Format("2006-01-02")
		default:
			return err
		}
		out.GeradoEm = time.Now()
		out.Titular, out.Secoes = p, secoes
		out.Aviso = "Notas fiscais, valores e vencimentos são mantidos por 5 anos por obrigação legal (CTN, art. 195 e 173)."
		out.NaoIncluido = naoIncluidoNoRelatorio
		return nil
	})
	return out, err
}

// anosGuardaFiscal é a guarda de notas fiscais e documentos contábeis (CTN, art. 195 e 173).
const anosGuardaFiscal = 5

// retencaoFiscal devolve o último dia da guarda fiscal da pessoa: 31/12 do ano da nota mais recente + 5 anos (a leitura mais longa
// do CTN, art. 173). Vazio quando não há nota emitida ou recebida.
func retencaoFiscal(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ate time.Time, temNota bool, err error) {
	var ultima *time.Time
	if err = tx.QueryRow(ctx, `SELECT greatest(
		(SELECT max(emissao) FROM notas_fiscais WHERE destinatario_id = $1 AND deleted_at IS NULL AND status IN ('autorizada', 'cancelada', 'denegada')),
		(SELECT max(emissao) FROM notas_servico WHERE tomador_id = $1 AND deleted_at IS NULL AND status IN ('aprovada', 'cancelada', 'denegada')),
		(SELECT max(emissao)::timestamptz FROM notas_compras WHERE fornecedor_id = $1 AND deleted_at IS NULL))`, id).Scan(&ultima); err != nil || ultima == nil {
		return time.Time{}, false, err
	}
	return time.Date(ultima.Year()+anosGuardaFiscal, 12, 31, 0, 0, 0, 0, time.UTC), true, nil
}

// contasEmAberto conta as contas a pagar e a receber ainda não quitadas: bloqueio total (o crédito ou a dívida ainda existe).
func contasEmAberto(ctx context.Context, tx pgx.Tx, id uuid.UUID) (n int, err error) {
	err = tx.QueryRow(ctx, `SELECT count(*) FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id
		WHERE l.pessoa_id = $1 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND NOT sf.quitado`, id).Scan(&n)
	if err != nil {
		return 0, err
	}
	// crédito que ainda existe: adiantamento a fornecedor com saldo e vale-compra ativo com saldo
	var creditos int
	err = tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM adiantamentos_fornecedor WHERE fornecedor_id = $1 AND estornado_em IS NULL AND saldo > 0)
		+ (SELECT count(*) FROM vales_compra WHERE cliente_id = $1 AND ativo AND saldo > 0)`, id).Scan(&creditos)
	return n + creditos, err
}

// bloquearMarketing revoga o consentimento de promoção e põe o e-mail na lista de bloqueio (serviço de marketing, que já tem essas
// funções) e revoga os contatos de WhatsApp/Telegram que são só deste titular.
func (s *Service) bloquearMarketing(ctx context.Context, tx pgx.Tx, p Pessoa, tels []string) (map[string]int, error) {
	linhas := map[string]int{}
	if s.Marketing != nil && p.Papel == Cliente {
		if err := s.Marketing.BloquearTitular(ctx, tx, p.ID, "Pedido do titular (LGPD)."); err != nil {
			return nil, err
		}
		linhas["marketing"] = 1
	}
	n, err := mensageria.RevogarConsentimentosDaPessoa(ctx, tx, p.ID, tels, "Pedido do titular (LGPD).")
	if err != nil {
		return nil, err
	}
	if n > 0 {
		linhas["msg_consentimentos.pessoa_id"] = n
	}
	return linhas, nil
}

// Anonimizar troca os dados pessoais por marcadores, mantendo valores e documentos fiscais.
//   - Conta em aberto: NÃO anonimiza (bloqueio total); só bloqueia o marketing.
//   - Nota fiscal ainda dentro da guarda de 5 anos: anonimização PARCIAL (nome e documento ficam, o resto vai) e a data em que dá para
//     anonimizar de vez. Depois da guarda, anonimização completa. Decisões em PENDENCIAS.md.
func (s *Service) Anonimizar(ctx context.Context, st storage.Storage, papel Papel, id uuid.UUID, in AnonimizarEntrada) (AnonimizarResultado, error) {
	if err := exigePrivacidade(ctx, papel, true); err != nil {
		return AnonimizarResultado{}, err
	}
	pin, err := in.PrivacidadeEntrada.normalizar()
	if err != nil {
		return AnonimizarResultado{}, err
	}
	var out AnonimizarResultado
	var chaves []string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		p, err := obter(ctx, tx, papel, id, true)
		if err != nil {
			return err
		}
		if p.AnonimizadoEm != nil && p.AnonimizacaoCompletaEm == nil {
			return apperr.Conflict("Este cadastro já foi anonimizado.")
		}
		if strings.ToUpper(strings.TrimSpace(in.Confirmacao)) != fmt.Sprintf("ANONIMIZAR %d", p.Codigo) {
			return apperr.Invalid(map[string]string{"confirmacao": fmt.Sprintf("Digite ANONIMIZAR %d para confirmar. Esta ação é irreversível.", p.Codigo)})
		}
		abertas, err := contasEmAberto(ctx, tx, id)
		if err != nil {
			return err
		}
		ate, temNota, err := retencaoFiscal(ctx, tx, id)
		if err != nil {
			return err
		}
		parcial := temNota && !time.Now().After(ate.Add(24*time.Hour-time.Second))
		completaEm := ""
		if parcial {
			completaEm = ate.AddDate(0, 0, 1).Format("2006-01-02")
		}
		if p.AnonimizadoEm != nil && parcial { // já parcial e ainda dentro da guarda
			return apperr.Conflict("Este cadastro já foi anonimizado em parte. A anonimização completa é possível a partir de " + dataBRTexto(completaEm) + ".")
		}
		tels, err := telefonesExclusivos(ctx, tx, p)
		if err != nil {
			return err
		}
		linhas, err := s.bloquearMarketing(ctx, tx, p, tels)
		if err != nil {
			return err
		}
		out.Cadastro = p
		if abertas > 0 {
			motivo := fmt.Sprintf("Há %d conta(s) em aberto: o crédito ou a dívida ainda existe e precisa do cadastro (bloqueio total até a quitação).", abertas)
			out.Resultado, out.Motivos, out.Linhas = "recusado_bloqueado", []string{motivo}, linhas
			out.SolicitacaoID, err = registrarSolicitacao(ctx, tx, papel, p, "anonimizacao", "", out.Resultado, motivo, pin, linhas)
			if err != nil {
				return err
			}
			return audit.Log(ctx, tx, string(papel), id, "anonimizacao_recusada", map[string]any{"solicitacao_id": out.SolicitacaoID, "motivos": out.Motivos, "marketing_bloqueado": true})
		}
		if chaves, err = anonimizarTudo(ctx, tx, papel, p, tels, parcial, completaEm, linhas); err != nil {
			return err
		}
		dosAbsorvidos, err := s.anonimizarAbsorvidos(ctx, tx, papel, p.ID, linhas)
		if err != nil {
			return fmt.Errorf("anonimizar os cadastros mesclados neste: %w", err)
		}
		chaves = append(chaves, dosAbsorvidos...)
		novo, err := obter(ctx, tx, papel, id, false)
		if err != nil {
			return err
		}
		out.Resultado, out.Linhas, out.Cadastro = "anonimizado", linhas, novo
		motivo := ""
		if parcial {
			out.Resultado, out.CompletaEm = "anonimizado_parcial", completaEm
			motivo = "Nota fiscal dentro da guarda de 5 anos: são mantidos apenas nome e documento até " + dataBRTexto(completaEm) + "."
			out.Motivos = []string{motivo}
		}
		out.SolicitacaoID, err = registrarSolicitacao(ctx, tx, papel, p, "anonimizacao", "", out.Resultado, motivo, pin, linhas, completaEm)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, string(papel), id, "anonimizado", map[string]any{"solicitacao_id": out.SolicitacaoID, "resultado": out.Resultado, "completa_em": completaEm, "linhas": linhas})
	})
	if err == nil && (out.Resultado == "anonimizado" || out.Resultado == "anonimizado_parcial") {
		s.apagarArquivos(ctx, st, chaves)
	}
	if db.Violou(err, db.PGLockIndisponivel) {
		return out, apperr.Conflict("Há outra operação em andamento neste cadastro. Nada foi alterado; tente novamente em instantes.")
	}
	return out, err
}

// anonimizarAbsorvidos alcança os cadastros que uma mesclagem absorveu neste, direta ou indiretamente: são o mesmo titular e guardam nome,
// contatos e histórico. Os documentos deles já passaram para este. Quem foi reativado voltou a ser um cadastro em uso e não é mexido.
func (s *Service) anonimizarAbsorvidos(ctx context.Context, tx pgx.Tx, papel Papel, destino uuid.UUID, linhas map[string]int) ([]string, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE m(id) AS (
			SELECT c.origem_id FROM cadastro_mesclagens c JOIN pessoas q ON q.id = c.origem_id AND NOT q.ativo WHERE c.destino_id = $1
			UNION SELECT c.origem_id FROM cadastro_mesclagens c JOIN m ON c.destino_id = m.id JOIN pessoas q ON q.id = c.origem_id AND NOT q.ativo)
		SELECT p.id FROM pessoas p JOIN m ON m.id = p.id
		WHERE p.id <> $1 AND p.papel = $2 AND (p.anonimizado_em IS NULL OR p.anonimizacao_completa_em IS NOT NULL) ORDER BY p.id`, destino, string(papel))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	var arquivos []string
	for _, id := range ids {
		a, err := obter(ctx, tx, papel, id, true, comExcluidos)
		if err != nil {
			return nil, err
		}
		tels, err := telefonesExclusivos(ctx, tx, a)
		if err != nil {
			return nil, err
		}
		marketing, err := s.bloquearMarketing(ctx, tx, a, tels)
		if err != nil {
			return nil, err
		}
		for chave, n := range marketing {
			linhas[chave] += n
		}
		chaves, err := anonimizarTudo(ctx, tx, papel, a, tels, false, "", linhas)
		if err != nil {
			return nil, err
		}
		arquivos = append(arquivos, chaves...)
		if err := audit.Log(ctx, tx, string(papel), id, "anonimizado", map[string]any{"resultado": "anonimizado", "junto_com": destino}); err != nil {
			return nil, err
		}
	}
	return arquivos, nil
}

// apagarArquivos apaga do armazenamento os arquivos já enfileirados na transação (arquivos_remocao_pendente). Falha: registra e deixa a
// chave na fila, que a varredura diária (eventos/tempo) repete até conseguir.
func (s *Service) apagarArquivos(ctx context.Context, st storage.Storage, chaves []string) {
	for _, k := range chaves {
		if err := st.Delete(ctx, k); err != nil && !errors.Is(err, fs.ErrNotExist) { // arquivo que já não existe está removido (idempotente)
			slog.ErrorContext(ctx, "privacidade: arquivo de dado pessoal não excluído; fica na fila de remoção", "key", k, "err", err)
			observ.Falha(ctx, "cadastros.privacidade.apagar_arquivo", err)
			continue
		}
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM arquivos_remocao_pendente WHERE storage_key = $1`, k)
			return err
		}); err != nil {
			slog.WarnContext(ctx, "privacidade: arquivo excluído, mas a fila de remoção não foi limpa", "key", k, "err", err)
		}
	}
}

func dataBRTexto(iso string) string { return br.DataBR(iso) }

// chavesAuditoriaMantidas são as únicas chaves do histórico dos documentos da pessoa que sobram (trilha fiscal e contábil, sem dado
// pessoal): números, valores, situação e chaves de acesso. Texto livre, nomes, endereços e e-mails saem (revisão H2).
var chavesAuditoriaMantidas = []string{"numero", "numero_venda", "numero_orcamento", "serie", "modelo", "status", "etapa", "tipo", "total", "valor", "valor_pago",
	"vencimento", "chave", "protocolo", "parcela", "parcelas", "origem", "ambiente", "loja_id", "situacao_id"}

// documentosAuditados diz, para cada entidade do audit_log que é documento da pessoa, como achar os ids ($1 = pessoa).
var documentosAuditados = map[string]string{
	"pedido": `SELECT id FROM pedidos WHERE cliente_id = $1`,
	// o pagamento pedido sobre uma compra (lgpd-59) fica na trilha como «lancamento», com o id da compra
	"lancamento": `SELECT id FROM lancamentos WHERE pessoa_id = $1 UNION SELECT id FROM creditos_cliente WHERE cliente_id = $1
		UNION SELECT id FROM compras WHERE fornecedor_id = $1`,
	// lgpd-59: o histórico do pedido de aprovação guarda o motivo, em texto livre
	"aprovacao":    `SELECT id FROM aprovacoes WHERE pessoa_id = $1 OR pessoa_antes_id = $1`,
	"boleto":       `SELECT b.id FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id WHERE l.pessoa_id = $1`,
	"nota_fiscal":  `SELECT id FROM notas_fiscais WHERE destinatario_id = $1`,
	"nota_servico": `SELECT id FROM notas_servico WHERE tomador_id = $1`,
	"nota_compra":  `SELECT id FROM notas_compras WHERE fornecedor_id = $1`,
	"compra":       `SELECT id FROM compras WHERE fornecedor_id = $1`,
	"vale_compra":  `SELECT id FROM vales_compra WHERE cliente_id = $1`,
	// revisão H-B: agenda, visita e devoluções guardam título/observação com o nome do cliente
	"agenda_item":      `SELECT id FROM agenda_itens WHERE pessoa_id = $1`,
	"visita":           `SELECT id FROM visitas WHERE pessoa_id = $1`,
	"devolucao":        `SELECT id FROM devolucoes WHERE cliente_id = $1`,
	"devolucao_compra": `SELECT id FROM devolucoes_compra WHERE fornecedor_id = $1`,
}

// anonimizarTudo percorre o mapa de tabelas de pessoas e limpa os dados pessoais; devolve as chaves de arquivo a apagar do armazenamento.
// Em modo parcial, nome, documento e inscrições ficam no cadastro (a nota fiscal exige) e a busca dos documentos não é refeita.
func anonimizarTudo(ctx context.Context, tx pgx.Tx, papel Papel, p Pessoa, tels []string, parcial bool, completaEm string, linhas map[string]int) ([]string, error) {
	conta := func(chave string, n int64) {
		if n > 0 {
			linhas[chave] += int(n)
		}
	}
	movidos, err := idsParaBusca(ctx, tx, papel, p.ID) // documentos com o nome na busca (refeita no fim, com o marcador)
	if err != nil {
		return nil, err
	}
	// mensagens do titular: as pendentes não saem mais; destino e texto de todas viram marcador (as em andamento ficam com o
	// marcador numa nova tentativa)
	var arquivos []string // arquivos a apagar do armazenamento (anexos de mensagem, foto de visita, anexos do cadastro)
	// lgpd-59: antes de o cadastro mudar, liga à pessoa os pedidos de aprovação que ainda não dizem de quem são (os gravados pela versão
	// anterior durante a troca de versão) e guarda as impressões: o que já está aprovado continua valendo com o cadastro anonimizado
	if _, err := tx.Exec(ctx, `SELECT app_vincular_aprovacoes($1)`, p.ID); err != nil {
		return nil, fmt.Errorf("ligar as aprovações: %w", err)
	}
	refazerImpressoes, err := aprovacao.PreservarNaAnonimizacao(ctx, tx, p.ID)
	if err != nil {
		return nil, fmt.Errorf("impressões das aprovações: %w", err)
	}
	// L5: os arquivos que o titular mandou pelo WhatsApp saem ANTES de o contato das conversas virar marcador
	recebidos, err := mensageria.ApagarMidiaDasConversas(ctx, tx, `c.pessoa_id = $1 OR c.contato = ANY($2)`, p.ID, append([]string{}, tels...))
	if err != nil {
		return nil, err
	}
	conta("anexos.conversa_midia", int64(len(recebidos)))
	arquivos = append(arquivos, recebidos...)
	if len(tels) > 0 {
		// pendentes e em andamento não saem mais (a reserva em curso termina sem reenviar); anexo, destino e texto viram marcador
		if _, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'bloqueada', reservado_ate = NULL, reserva_token = NULL WHERE destino = ANY($1) AND estado IN ('pendente', 'em_andamento')`, tels); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT arquivo_ref FROM msg_outbox WHERE destino = ANY($1) AND coalesce(arquivo_ref, '') <> ''`, tels)
		if err != nil {
			return nil, err
		}
		refs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		arquivos = append(arquivos, refs...)
		tag, err := tx.Exec(ctx, `UPDATE msg_outbox SET destino = $2, texto = $2, arquivo_ref = '', arquivo_nome = '', arquivo_tipo = '' WHERE destino = ANY($1)`, tels, MarcadorAnonimo)
		if err != nil {
			return nil, err
		}
		conta("msg_outbox.destino", tag.RowsAffected())
		tag, err = tx.Exec(ctx, sqlAnonimizarConversasDoTelefone, tels, p.ID)
		if err != nil {
			return nil, err
		}
		conta("msg_conversa_msgs.texto", tag.RowsAffected())
	}
	rows, err := tx.Query(ctx, `SELECT foto_key FROM visitas WHERE pessoa_id = $1 AND coalesce(foto_key, '') <> ''`, p.ID)
	if err != nil {
		return nil, err
	}
	fotos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	arquivos = append(arquivos, fotos...)
	for _, v := range vinculosPessoa {
		t := tratamentosPrivacidade[v.Tabela+"."+v.Coluna]
		if t.Anonimizar == "" {
			continue
		}
		tag, err := tx.Exec(ctx, t.Anonimizar, p.ID)
		if err != nil {
			return nil, fmt.Errorf("anonimizar %s.%s: %w", v.Tabela, v.Coluna, err)
		}
		conta(v.Tabela+"."+v.Coluna, tag.RowsAffected())
	}
	n, err := anonimizarLeadsDoTitular(ctx, tx, p, tels) // CRM-G10: leads sem cadastro ligado (e-mail e telefone do titular)
	if err != nil {
		return nil, fmt.Errorf("anonimizar leads: %w", err)
	}
	conta("prospeccoes.leads", n)
	for _, m := range tratamentosDerivados(papel) {
		tag, err := tx.Exec(ctx, m.Anonimizar, p.ID)
		if err != nil {
			return nil, fmt.Errorf("anonimizar %s: %w", m.Chave, err)
		}
		conta(m.Chave, tag.RowsAffected())
	}
	// ligados por tipo + id: anotações viram marcador; arquivos (inclui a foto) são apagados
	tag, err := tx.Exec(ctx, `UPDATE anotacoes SET texto = $3 WHERE entidade = $2 AND entidade_id = $1`, p.ID, string(papel), MarcadorAnonimo)
	if err != nil {
		return nil, err
	}
	conta("anotacoes.entidade_id", tag.RowsAffected())
	rows, err = tx.Query(ctx, `DELETE FROM anexos WHERE entidade IN ($2, $2 || ':foto') AND entidade_id = $1 RETURNING storage_key`, p.ID, string(papel))
	if err != nil {
		return nil, err
	}
	anexos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	conta("anexos.entidade_id", int64(len(anexos)))
	arquivos = append(arquivos, anexos...)
	// histórico de alterações do cadastro guarda os dados antigos: fica só o fato de que houve a alteração
	tag, err = tx.Exec(ctx, `UPDATE audit_log SET dados = '{"anonimizado": true}'::jsonb WHERE entidade = $2 AND entidade_id = $1 AND dados IS NOT NULL AND acao NOT IN ('anonimizado', 'anonimizacao_recusada', 'relatorio_titular') AND dados <> '{"anonimizado": true}'::jsonb`, p.ID, string(papel))
	if err != nil {
		return nil, err
	}
	conta("audit_log.entidade_id", tag.RowsAffected())
	tag, err = tx.Exec(ctx, `UPDATE audit_log SET dados = dados - 'origem' - 'antes' WHERE entidade = $2 AND acao IN ('mesclado', 'mesclado_em') AND dados->>'origem_id' = $1::text`, p.ID, string(papel))
	if err != nil {
		return nil, err
	}
	conta("audit_log.mesclagem", tag.RowsAffected())
	// histórico dos documentos da pessoa (pedidos, contas, boletos, notas): só a trilha fiscal e contábil sem dado pessoal
	for _, ent := range slices.Sorted(maps.Keys(documentosAuditados)) {
		ids := documentosAuditados[ent]
		tag, err := tx.Exec(ctx, `UPDATE audit_log SET dados = CASE WHEN jsonb_typeof(dados) = 'object' THEN
				coalesce((SELECT jsonb_object_agg(k, v) FROM jsonb_each(dados) e(k, v) WHERE k = ANY($3)
					AND (jsonb_typeof(v) IN ('number', 'boolean') OR (jsonb_typeof(v) = 'string' AND length(v #>> '{}') <= 60 AND (v #>> '{}') !~ '[@ ]'))), '{}'::jsonb) || '{"anonimizado": true}'::jsonb
			ELSE '{"anonimizado": true}'::jsonb END
			WHERE entidade = $2 AND dados IS NOT NULL AND dados <> '{"anonimizado": true}'::jsonb AND entidade_id IN (`+ids+`)`, p.ID, ent, chavesAuditoriaMantidas)
		if err != nil {
			return nil, fmt.Errorf("anonimizar histórico de %s: %w", ent, err)
		}
		conta("audit_log."+ent, tag.RowsAffected())
	}
	// lgpd-59: o motivo da aprovação também fica no histórico do documento, mesmo do que já não aponta para a pessoa (a troca salva)
	tag, err = tx.Exec(ctx, `UPDATE audit_log l SET dados = l.dados - 'motivo' FROM aprovacoes a
		WHERE (a.pessoa_id = $1 OR a.pessoa_antes_id = $1) AND l.entidade IN ('compra', 'pedido', 'lancamento') AND l.entidade_id = a.alvo_id
			AND l.dados->>'aprovacao_id' = a.id::text AND l.dados ? 'motivo'`, p.ID)
	if err != nil {
		return nil, fmt.Errorf("anonimizar os motivos das aprovações: %w", err)
	}
	conta("audit_log.aprovacao_motivo", tag.RowsAffected())
	// histórico das ações da IA e dos pedidos do MCP que citam a pessoa (ids por texto), antes de apagar o texto dessas linhas
	termos := termosDaPessoa(p, tels)
	if len(termos) > 0 {
		for _, ent := range slices.Sorted(maps.Keys(auditadosPorTexto)) {
			ids := auditadosPorTexto[ent]
			tag, err := tx.Exec(ctx, `UPDATE audit_log SET dados = '{"anonimizado": true}'::jsonb
				WHERE entidade = $2 AND dados IS NOT NULL AND dados <> '{"anonimizado": true}'::jsonb AND entidade_id IN (`+ids+`)`, termos, ent)
			if err != nil {
				return nil, fmt.Errorf("anonimizar histórico de %s: %w", ent, err)
			}
			conta("audit_log."+ent, tag.RowsAffected())
		}
		if err := anonimizarIA(ctx, tx, p, tels, conta); err != nil {
			return nil, fmt.Errorf("anonimizar conversas e ações da IA: %w", err)
		}
	}

	// o cadastro. Completa: nome, documento, contatos e endereço viram marcadores. Parcial: nome, documento e inscrições ficam
	// (a nota fiscal exige) e o resto sai. Em ambos fica inativo.
	inativo := false
	vazio := ""
	marcado := PessoaInput{TipoPessoa: p.TipoPessoa, Ativo: &inativo, Nome: fmt.Sprintf("%s #%d", MarcadorAnonimo, p.Codigo), Pais: p.Pais, AvisoVenda: &vazio,
		Enderecos: []Endereco{{Principal: true, Logradouro: MarcadorAnonimo}}}
	if parcial {
		marcado = PessoaInput{TipoPessoa: p.TipoPessoa, Ativo: &inativo, Nome: p.Nome, RazaoSocial: p.RazaoSocial, Documento: p.Documento, IE: p.IE, IEIsento: p.IEIsento,
			TipoContribuinte: p.TipoContribuinte, IM: p.IM, Pais: p.Pais, AvisoVenda: &vazio}
	}
	if papel != Transportadora {
		marcado.CondicaoPagamentoID = &vazio
	}
	if err := gravar(ctx, tx, p.ID, p.Codigo, marcado); err != nil {
		return nil, err
	}
	var completa any
	if parcial {
		completa = completaEm
	}
	var foto *string
	if err := tx.QueryRow(ctx, `SELECT foto_key FROM pessoas WHERE id = $1`, p.ID).Scan(&foto); err != nil {
		return nil, err
	}
	if foto != nil && *foto != "" {
		arquivos = append(arquivos, *foto)
	}
	if _, err := tx.Exec(ctx, `UPDATE pessoas SET foto_key = NULL, anonimizado_em = now(), anonimizacao_completa_em = $2::date WHERE id = $1`, p.ID, completa); err != nil {
		return nil, err
	}
	linhas["pessoas.id"]++
	if !parcial {
		if err := refrescarBusca(ctx, tx, p.ID, movidos); err != nil {
			return nil, err
		}
	}
	// depois da última gravação nos documentos: a versão que ficou é a que a aprovação guarda
	if err := refazerImpressoes(); err != nil {
		return nil, fmt.Errorf("refazer as impressões das aprovações: %w", err)
	}
	// enfileira na mesma transação: se o armazenamento falhar depois do commit, a varredura diária repete
	for _, k := range arquivos {
		if _, err := tx.Exec(ctx, `INSERT INTO arquivos_remocao_pendente (id, storage_key, origem) VALUES (gen_random_uuid(), $1, 'privacidade') ON CONFLICT DO NOTHING`, k); err != nil {
			return nil, err
		}
	}
	return arquivos, nil
}

// Solicitacoes lista os pedidos do titular já atendidos (a ficha usa com pessoa_id; a lista geral e o MCP, sem).
func (s *Service) Solicitacoes(ctx context.Context, f FiltroSolicitacoes) ([]Solicitacao, int, error) {
	if err := perms.Require(ctx, PermPrivacidade); err != nil {
		return nil, 0, err
	}
	j := s.db.Janela(ctx, f.Page, f.PerPage, 500)
	var out []Solicitacao
	var total int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		where, args := `WHERE ($1::uuid IS NULL OR t.pessoa_id = $1) AND ($2 = '' OR t.tipo = $2)`, []any{nil, f.Tipo}
		if f.PessoaID != "" {
			u, err := uuid.Parse(f.PessoaID)
			if err != nil {
				return apperr.Invalid(map[string]string{"pessoa_id": "Id inválido."})
			}
			args[0] = u
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM titular_solicitacoes t `+where, args...).Scan(&total); err != nil {
			return err
		}
		// x:ok sql: where é literal montado acima só com placeholders $n (valores em args); a janela é de inteiros (db.Janela)
		rows, err := tx.Query(ctx, `SELECT t.id, t.tipo, t.papel, t.pessoa_id, t.pessoa_codigo, p.nome, t.formato, t.solicitante, t.solicitada_em::text, t.prazo_em::text,
				t.resultado, coalesce(t.completa_em::text, ''), t.motivo, t.resumo, t.por_nome, t.canal, t.atendida_em, (t.atendida_em AT TIME ZONE 'America/Sao_Paulo')::date <= t.prazo_em
			FROM titular_solicitacoes t JOIN pessoas p ON p.id = t.pessoa_id `+where+` ORDER BY t.atendida_em DESC`+j.SQL(), args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x Solicitacao, err error) {
			err = r.Scan(&x.ID, &x.Tipo, &x.Papel, &x.PessoaID, &x.PessoaCodigo, &x.PessoaNome, &x.Formato, &x.Solicitante, &x.SolicitadaEm, &x.PrazoEm,
				&x.Resultado, &x.CompletaEm, &x.Motivo, &x.Resumo, &x.PorNome, &x.Canal, &x.AtendidaEm, &x.NoPrazo)
			return
		})
		return err
	})
	if out == nil {
		out = []Solicitacao{}
	}
	return out, total, err
}
