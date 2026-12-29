package financeiro

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro/ofx"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Conciliação bancária (F-07): importa o extrato OFX de uma conta bancária e casa cada linha do banco com um lançamento.
// Quem dá a baixa é o mesmo código das baixas (registrarBaixa); aqui só se escolhe o que baixar.

const permVerExtrato = "financeiro.pagar.ver|financeiro.receber.ver"

// ---------- Tipos ----------

type ExtratoBancario struct {
	ID            uuid.UUID `json:"id"`
	LojaID        uuid.UUID `json:"loja_id"`
	LojaNome      string    `json:"loja_nome"`
	ContaID       uuid.UUID `json:"conta_id"`
	ContaNome     string    `json:"conta_nome"`
	ArquivoNome   string    `json:"arquivo_nome"`
	Banco         string    `json:"banco" doc:"Instituição informada no arquivo (pode ficar vazio)"`
	Formato       string    `json:"formato" enum:"sgml,xml"`
	PeriodoInicio string    `json:"periodo_inicio"`
	PeriodoFim    string    `json:"periodo_fim"`
	SaldoFinal    string    `json:"saldo_final" doc:"Saldo informado pelo banco no fim do extrato (vazio se o arquivo não trouxe)"`
	SaldoData     string    `json:"saldo_data"`
	Linhas        int       `json:"linhas"`
	Conciliadas   int       `json:"conciliadas"`
	Ignoradas     int       `json:"ignoradas"`
	Pendentes     int       `json:"pendentes"`
	Situacao      string    `json:"situacao" enum:"andamento,concluida" doc:"andamento = ainda tem linha pendente"`
	ImportadoPor  string    `json:"importado_por"`
	CriadoEm      time.Time `json:"criado_em"`
}

// ExtratoPrevia é o que a leitura do arquivo encontrou. Na prévia nada foi gravado.
type ExtratoPrevia struct {
	ArquivoNome   string   `json:"arquivo_nome"`
	Formato       string   `json:"formato" enum:"sgml,xml"`
	Banco         string   `json:"banco"`
	ContaOFX      string   `json:"conta_ofx" doc:"Número da conta dentro do arquivo"`
	PeriodoInicio string   `json:"periodo_inicio"`
	PeriodoFim    string   `json:"periodo_fim"`
	SaldoFinal    string   `json:"saldo_final"`
	SaldoData     string   `json:"saldo_data"`
	Linhas        int      `json:"linhas" doc:"Movimentações no arquivo"`
	Novas         int      `json:"novas" doc:"Ainda não importadas para esta conta"`
	JaImportadas  int      `json:"ja_importadas" doc:"Já estão em outro extrato desta conta (mesmo FITID): não são repetidas"`
	Creditos      string   `json:"creditos" doc:"Soma das entradas novas"`
	Debitos       string   `json:"debitos" doc:"Soma das saídas novas (positivo)"`
	Avisos        []string `json:"avisos"`
}

type ExtratoImportado struct {
	ExtratoPrevia
	ExtratoID       *uuid.UUID `json:"extrato_id" doc:"Vazio quando todas as linhas do arquivo já tinham sido importadas"`
	AutoConciliadas int        `json:"auto_conciliadas" doc:"Linhas que as regras salvas automáticas já conciliaram na importação (um lote de origem importacao)"`
	AutoFalhas      int        `json:"auto_falhas" doc:"Linhas em que a regra automática não pôde ser aplicada (por exemplo, período fechado): permanecem pendentes"`
}

type FiltroExtratos struct {
	ContaID  string `query:"conta_id"`
	LojaID   string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Situacao string `query:"situacao" enum:"andamento,concluida," doc:"Vazio: todos"`
	De       string `query:"de" doc:"Extratos que terminam depois desta data (AAAA-MM-DD)"`
	Ate      string `query:"ate" doc:"Extratos que começam antes desta data (AAAA-MM-DD)"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" minimum:"1" maximum:"200"`
}

type PaginaExtratos struct {
	Items   []ExtratoBancario `json:"items"`
	Total   int               `json:"total"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
}

// ---------- Leitura do arquivo ----------
var (
	// sem teto de tamanho: o número grudado em mais dígitos é lido inteiro e recusado, nunca cortado (ROB-131)
	reDocumento = regexp.MustCompile(`\d[\d./-]{9,}\d`)
	// CNPJ alfanumérico (letras nas 12 primeiras posições), com ou sem pontuação
	reCNPJAlfa = regexp.MustCompile(`(?i)\b[0-9A-Z]{2}\.?[0-9A-Z]{3}\.?[0-9A-Z]{3}/?[0-9A-Z]{4}-?\d{2}\b`)
)

// chaveDocumento lê um campo que é só o documento (célula da planilha, campo do banco) e devolve o CPF (11 números) ou o CNPJ
// (numérico ou alfanumérico, com dígito verificador certo) na forma do br.Doc, para comparar com o cadastro. Devolve "" no resto:
// nome, passaporte ou número misturado com texto. Ficar só com os dígitos ligava um CNPJ com letras à pessoa errada (ROB-131).
func chaveDocumento(s string) string {
	if d, ok := br.DocDeTexto(s); ok {
		return d
	}
	return ""
}

// documentoNoTexto procura um CPF ou CNPJ válido no texto do banco (o OFX não tem campo próprio para isso).
func documentoNoTexto(s string) string {
	for _, m := range reDocumento.FindAllString(s, -1) {
		d := br.Digits(m)
		if br.ValidDoc(d) {
			return d
		}
	}
	for _, m := range reCNPJAlfa.FindAllString(s, -1) {
		if d := br.DocCNPJ(m); br.ValidCNPJ(d) {
			return d
		}
	}
	return ""
}

type linhaNova struct {
	ofx.Transacao
	chave string
	doc   string
}

type analise struct {
	conta    ContaBancaria
	ex       *ofx.Extrato
	novas    []linhaNova
	repetida int
	avisos   []string
}

func hash8(partes ...string) string {
	h := sha1.Sum([]byte(strings.Join(partes, "|")))
	return hex.EncodeToString(h[:4])
}

func erroOFX(err error) error {
	var e *ofx.Erro
	if errors.As(err, &e) {
		return apperr.Invalid(map[string]string{"arquivo": e.Msg})
	}
	return err
}

// analisar lê o arquivo e separa o que é novo do que já foi importado nesta conta.
func analisar(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, conteudo []byte) (*analise, error) {
	ex, err := ofx.Parse(conteudo)
	if err != nil {
		return nil, erroOFX(err)
	}
	return analisarExtrato(ctx, tx, contaID, ex)
}

// analisarExtrato separa o que é novo do que já foi importado, venha o extrato de um arquivo OFX ou da API do banco (F-20).
func analisarExtrato(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, ex *ofx.Extrato) (*analise, error) {
	conta, err := obterConta(ctx, tx, contaID)
	if err != nil {
		return nil, err
	}
	if !conta.Ativo {
		return nil, apperr.Invalid(map[string]string{"conta_id": "Esta conta bancária está inativa."})
	}
	a := &analise{conta: conta, ex: ex}
	if d := ex.Descartadas; d > 0 {
		a.avisos = append(a.avisos, fmt.Sprintf("%s de valor zero %s.", texto.Plural(d, "movimentação", "movimentações"), texto.Forma(d, "foi desconsiderada", "foram desconsideradas")))
	}
	if x, c := strings.TrimLeft(br.Digits(ex.ContaOFX), "0"), strings.TrimLeft(br.Digits(conta.Conta), "0"); x != "" && c != "" && !strings.Contains(x, c) && !strings.Contains(c, x) {
		a.avisos = append(a.avisos, fmt.Sprintf("O arquivo é da conta %s, e a conta escolhida tem o número %s. Confira se escolheu a conta certa.", ex.ContaOFX, conta.Conta))
	}
	chaves := make([]string, 0, len(ex.Transacoes)*2)
	for _, t := range ex.Transacoes {
		chaves = append(chaves, t.Chave, t.Chave+"~"+hash8(t.Data.Format("2006-01-02"), t.Valor.StringFixed(2), t.Descricao))
	}
	type existente struct {
		data  time.Time
		valor decimal.Decimal
	}
	exist := map[string]existente{}
	rows, err := tx.Query(ctx, `SELECT chave, data, valor FROM extrato_linhas WHERE conta_id = $1 AND chave = ANY($2)`, contaID, chaves)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var e existente
		if err := rows.Scan(&k, &e.data, &e.valor); err != nil {
			rows.Close()
			return nil, err
		}
		exist[k] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, t := range ex.Transacoes {
		chave := t.Chave
		if e, ok := exist[chave]; ok {
			if e.data.Equal(t.Data) && e.valor.Equal(t.Valor) {
				a.repetida++
				continue
			}
			// o banco reaproveitou o FITID para outra movimentação: a linha é nova, com a chave ajustada
			chave = t.Chave + "~" + hash8(t.Data.Format("2006-01-02"), t.Valor.StringFixed(2), t.Descricao)
			if _, ok := exist[chave]; ok {
				a.repetida++
				continue
			}
		}
		a.novas = append(a.novas, linhaNova{Transacao: t, chave: chave, doc: documentoNoTexto(t.Descricao)})
	}
	return a, nil
}

func (a *analise) previa(nome string) ExtratoPrevia {
	p := ExtratoPrevia{ArquivoNome: nome, Formato: a.ex.Formato, Banco: a.ex.Banco, ContaOFX: a.ex.ContaOFX,
		PeriodoInicio: a.ex.Inicio.Format("2006-01-02"), PeriodoFim: a.ex.Fim.Format("2006-01-02"),
		Linhas: len(a.ex.Transacoes), Novas: len(a.novas), JaImportadas: a.repetida, Avisos: append([]string{}, a.avisos...)}
	if a.ex.SaldoFinal != nil {
		p.SaldoFinal = num.S2(*a.ex.SaldoFinal)
	}
	p.SaldoData = num.DStr(a.ex.SaldoData)
	cred, deb := decimal.Zero, decimal.Zero
	for _, n := range a.novas {
		if n.Valor.IsPositive() {
			cred = cred.Add(n.Valor)
		} else {
			deb = deb.Sub(n.Valor)
		}
	}
	p.Creditos, p.Debitos = num.S2(cred), num.S2(deb)
	return p
}

// nomeExtratoPadrao é o nome gravado quando o arquivo de extrato chega sem nome (o tamanho é texto.NomeArquivoMax).
const nomeExtratoPadrao = "extrato.ofx"

// exigirExtrato é a regra de quem importa extrato e mexe nas regras de conciliação: baixar e ver o extrato.
func exigirExtrato(ctx context.Context) error {
	if err := perms.Require(ctx, permBaixar); err != nil {
		return err
	}
	return perms.Require(ctx, permVerExtrato)
}

// PrevisualizarExtrato lê o arquivo e mostra o que seria importado, sem gravar nada.
func (s *Service) PrevisualizarExtrato(ctx context.Context, contaID uuid.UUID, nome string, conteudo []byte) (ExtratoPrevia, error) {
	if err := exigirExtrato(ctx); err != nil {
		return ExtratoPrevia{}, err
	}
	var out ExtratoPrevia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		a, err := analisar(ctx, tx, contaID, conteudo)
		if err != nil {
			return err
		}
		out = a.previa(texto.NomeArquivo(nome, nomeExtratoPadrao, texto.NomeArquivoMax))
		return nil
	})
	return out, err
}

// ImportarExtrato grava o extrato. Linhas que já foram importadas nesta conta (mesmo FITID) são puladas, então
// reenviar o mesmo arquivo, ou um arquivo que se sobrepõe ao anterior, não duplica nada.
func (s *Service) ImportarExtrato(ctx context.Context, contaID uuid.UUID, nome string, conteudo []byte) (ExtratoImportado, error) {
	if err := exigirExtrato(ctx); err != nil {
		return ExtratoImportado{}, err
	}
	var out ExtratoImportado
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// serializa importações da mesma conta: duas pessoas enviando o mesmo arquivo juntas não duplicam linhas
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "extrato:"+contaID.String()); err != nil {
			return err
		}
		a, err := analisar(ctx, tx, contaID, conteudo)
		if err != nil {
			return err
		}
		out, err = s.gravarExtrato(ctx, tx, contaID, texto.NomeArquivo(nome, nomeExtratoPadrao, texto.NomeArquivoMax), a, authctx.Atual(ctx).LojaID)
		return err
	})
	return out, err
}

// gravarExtrato grava as linhas novas já analisadas (OFX ou API) e aplica as regras automáticas. A transação já tem o bloqueio da conta.
func (s *Service) gravarExtrato(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, nome string, a *analise, lojaID uuid.UUID) (ExtratoImportado, error) {
	var out ExtratoImportado
	err := func() error {
		out.ExtratoPrevia = a.previa(nome)
		if len(a.novas) == 0 {
			return nil
		}
		p := authctx.Atual(ctx)
		p.LojaID = lojaID
		var criador *uuid.UUID
		if id := p.AtorID(); id != uuid.Nil {
			criador = &id
		}
		// o período do lote cobre só as linhas gravadas
		ini, fim := a.novas[0].Data, a.novas[0].Data
		for _, n := range a.novas {
			if n.Data.Before(ini) {
				ini = n.Data
			}
			if n.Data.After(fim) {
				fim = n.Data
			}
		}
		if a.ex.Inicio.Before(ini) && !a.ex.Inicio.IsZero() {
			ini = a.ex.Inicio
		}
		if a.ex.Fim.After(fim) {
			fim = a.ex.Fim
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO extratos (id, tenant_id, loja_id, conta_id, arquivo_nome, formato, banco, conta_ofx, periodo_inicio, periodo_fim, saldo_final, saldo_data, importado_por, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			id, p.LojaID, contaID, nome, a.ex.Formato, a.ex.Banco, a.ex.ContaOFX, ini, fim, a.ex.SaldoFinal, a.ex.SaldoData, p.Nome, criador); err != nil {
			return err
		}
		gravadas := 0
		for _, n := range a.novas {
			tag, err := tx.Exec(ctx, `INSERT INTO extrato_linhas (id, tenant_id, extrato_id, conta_id, chave, fitid, tipo_ofx, data, valor, descricao, documento, contraparte_doc)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT (tenant_id, conta_id, chave) DO NOTHING`,
				uuid.Must(uuid.NewV7()), id, contaID, n.chave, n.FITID, n.Tipo, n.Data, n.Valor, n.Descricao, n.Documento, n.doc)
			if err != nil {
				return err
			}
			gravadas += int(tag.RowsAffected())
		}
		if gravadas == 0 {
			_, err := tx.Exec(ctx, `DELETE FROM extratos WHERE id = $1`, id)
			out.Novas, out.JaImportadas = 0, out.Linhas
			return err
		}
		out.Novas, out.JaImportadas = gravadas, out.Linhas-gravadas
		if _, err := tx.Exec(ctx, `UPDATE extratos SET linhas = $2 WHERE id = $1`, id, gravadas); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contas_bancarias SET ultima_atualizacao = now() WHERE id = $1`, contaID); err != nil {
			return err
		}
		out.ExtratoID = &id
		if err := audit.Log(ctx, tx, "extrato", id, "importado", map[string]any{"arquivo": nome, "conta": a.conta.Nome, "linhas": gravadas, "repetidas": out.JaImportadas}); err != nil {
			return err
		}
		// OE-14: as regras salvas marcadas como automáticas resolvem as linhas novas; o que falhar fica pendente
		var err error
		out.AutoConciliadas, out.AutoFalhas, err = s.aplicarRegrasAutomaticas(ctx, tx, id)
		return err
	}()
	return out, err
}

// ---------- Lista e detalhe ----------

const extratoSelect = `SELECT e.id, e.loja_id, lj.nome, e.conta_id, cb.nome, e.arquivo_nome, e.banco, e.formato, e.periodo_inicio, e.periodo_fim,
		e.saldo_final, e.saldo_data, c.total, c.conciliadas, c.ignoradas, c.pendentes, coalesce(e.importado_por,''), e.created_at
	FROM extratos e
	JOIN lojas lj ON lj.id = e.loja_id
	JOIN contas_bancarias cb ON cb.id = e.conta_id
	JOIN LATERAL (SELECT count(*)::int AS total, (count(*) FILTER (WHERE situacao = 'conciliada'))::int AS conciliadas,
			(count(*) FILTER (WHERE situacao = 'ignorada'))::int AS ignoradas, (count(*) FILTER (WHERE situacao = 'pendente'))::int AS pendentes
		FROM extrato_linhas WHERE extrato_id = e.id) c ON true`

func lerExtrato(r pgx.CollectableRow) (ExtratoBancario, error) {
	var e ExtratoBancario
	var ini, fim time.Time
	var saldo *decimal.Decimal
	var saldoData *time.Time
	err := r.Scan(&e.ID, &e.LojaID, &e.LojaNome, &e.ContaID, &e.ContaNome, &e.ArquivoNome, &e.Banco, &e.Formato, &ini, &fim,
		&saldo, &saldoData, &e.Linhas, &e.Conciliadas, &e.Ignoradas, &e.Pendentes, &e.ImportadoPor, &e.CriadoEm)
	e.PeriodoInicio, e.PeriodoFim = ini.Format("2006-01-02"), fim.Format("2006-01-02")
	if saldo != nil {
		e.SaldoFinal = num.S2(*saldo)
	}
	e.SaldoData = num.DStr(saldoData)
	e.Situacao = "concluida"
	if e.Pendentes > 0 {
		e.Situacao = "andamento"
	}
	return e, err
}

func obterExtrato(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ExtratoBancario, error) {
	rows, err := tx.Query(ctx, extratoSelect+` WHERE e.id = $1`, id)
	if err != nil {
		return ExtratoBancario{}, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, lerExtrato)
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Extrato")
	}
	if err != nil {
		return e, err
	}
	return e, perms.RequireLoja(ctx, tx, e.LojaID)
}

func (s *Service) ListarExtratos(ctx context.Context, fl FiltroExtratos) (PaginaExtratos, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return PaginaExtratos{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 200)
	page, per = j.Page, j.Per
	out := PaginaExtratos{Items: []ExtratoBancario{}, Page: page, PerPage: per}
	f := apperr.Fields{}
	de, ate := num.Data(f, "de", fl.De, false), num.Data(f, "ate", fl.Ate, false)
	conta, temConta := db.IDFiltro(f, "conta_id", fl.ContaID)
	db.OpcaoFiltro(f, "situacao", fl.Situacao, "andamento", "concluida")
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes()
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID); err != nil {
			return err
		} else if filtrar {
			c.Add("e.loja_id = ANY(?)", lojas)
		}
		if temConta {
			c.Add("e.conta_id = ?", conta)
		}
		switch fl.Situacao {
		case "andamento":
			c.Raw("c.pendentes > 0")
		case "concluida":
			c.Raw("c.pendentes = 0")
		}
		if de != nil {
			c.Add("e.periodo_fim >= ?", *de)
		}
		if ate != nil {
			c.Add("e.periodo_inicio <= ?", *ate)
		}
		w := ""
		if len(c.Onde) > 0 {
			w = " WHERE " + strings.Join(c.Onde, " AND ")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+extratoSelect+w+`) x`, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, extratoSelect+w+` ORDER BY e.periodo_fim DESC, e.created_at DESC`+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerExtrato)
		return err
	})
	if out.Items == nil {
		out.Items = []ExtratoBancario{}
	}
	return out, err
}

func (s *Service) ObterExtrato(ctx context.Context, id uuid.UUID) (ExtratoBancario, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return ExtratoBancario{}, err
	}
	var out ExtratoBancario
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterExtrato(ctx, tx, id)
		return err
	})
	return out, err
}

// ExcluirExtrato desfaz uma importação (por exemplo, feita na conta errada). Só vale enquanto nenhuma linha estiver
// conciliada: as linhas voltam a poder ser importadas.
func (s *Service) ExcluirExtrato(ctx context.Context, id uuid.UUID) error {
	if err := exigirExtrato(ctx); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := obterExtrato(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT id FROM extrato_linhas WHERE extrato_id = $1 FOR UPDATE`, id); err != nil { // quem concilia trava a linha primeiro
			return err
		}
		var conciliadas int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM extrato_linhas WHERE extrato_id = $1 AND situacao = 'conciliada'`, id).Scan(&conciliadas); err != nil {
			return err
		}
		if conciliadas > 0 {
			return apperr.Conflict(fmt.Sprintf("Este extrato tem %s. Desfaça %s antes de excluir a importação.", texto.Plural(conciliadas, "linha conciliada", "linhas conciliadas"), texto.Forma(conciliadas, "a conciliação", "as conciliações")))
		}
		if _, err := tx.Exec(ctx, `DELETE FROM extratos WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "extrato", id, "excluido", map[string]any{"arquivo": e.ArquivoNome, "linhas": e.Linhas})
	})
}
