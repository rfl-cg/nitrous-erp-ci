package financeiro

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
)

// CAD-03: extrato do cliente e do fornecedor, o documento que se entrega à pessoa. Lê as contas a receber (cliente) ou a pagar
// (fornecedor) e as baixas, a mesma fonte das telas de Financeiro; devoluções e vales entram só como informação (o abatimento
// da devolução já está no valor da conta). Respeita as lojas do usuário (S-04). O PDF usa a folha do Financeiro (pdf_folha.go,
// a mesma do recibo e da fatura) e o e-mail segue o envio dos documentos (limite, mailer.Preparar, EmailComLogo).

// NotaExtrato avisa que o extrato mostra os valores de hoje das contas: a devolução reduz a conta em que foi abatida, também no passado.
const NotaExtrato = "Valores atuais das contas: a devolução de venda ou de compra reduz o valor da conta em que foi abatida, também nos períodos anteriores, e por isso o saldo anterior já a considera. Devoluções e vales aparecem só como informação."

// ExtratoLinha é um movimento do extrato. Débito aumenta o saldo (conta emitida) e crédito diminui (baixa);
// devolução e vale são informativos: mostram o valor em "informativo" e não mexem no saldo.
type ExtratoLinha struct {
	Data        string  `json:"data" doc:"AAAA-MM-DD (competência da conta ou data da baixa)"`
	Tipo        string  `json:"tipo" enum:"titulo,baixa,devolucao,vale" doc:"titulo = conta emitida; baixa = recebimento ou pagamento; devolucao e vale são informativos"`
	Numero      *int64  `json:"numero" doc:"Número da conta no Financeiro (vazio no vale)"`
	Descricao   string  `json:"descricao"`
	Vencimento  *string `json:"vencimento" doc:"Vencimento da conta (títulos e baixas)"`
	Debito      string  `json:"debito"`
	Credito     string  `json:"credito"`
	Informativo string  `json:"informativo" doc:"Valor das linhas informativas (devolução e vale); não compõe o saldo"`
	Saldo       string  `json:"saldo" doc:"Saldo corrente depois do movimento"`
}

// ExtratoLimite é o limite de crédito do cliente na data da consulta.
type ExtratoLimite struct {
	Limite       *string `json:"limite" doc:"Vazio: sem limite" sensivel:"credito"`
	EmUso        string  `json:"em_uso" sensivel:"credito"`
	Comprometido string  `json:"comprometido" doc:"Vendas aprovadas que ainda não lançaram financeiro" sensivel:"credito"`
	Disponivel   *string `json:"disponivel" doc:"Limite menos o em uso e o comprometido (vazio sem limite)" sensivel:"credito"`
	// PERM-17: «credito» aqui = os valores acima não vieram (nulo não quer dizer «sem limite»)
	CamposOcultos []string `json:"campos_ocultos,omitempty" required:"false"`
}

// ExtratoPessoa é o extrato do período. Para o fornecedor, o saldo é o que a empresa deve a ele.
type ExtratoPessoa struct {
	PessoaID      uuid.UUID      `json:"pessoa_id"`
	Papel         string         `json:"papel" enum:"cliente,fornecedor"`
	Nome          string         `json:"nome"`
	Documento     string         `json:"documento" sensivel:"pessoal"`
	Empresa       string         `json:"empresa"`
	De            string         `json:"de"`
	Ate           string         `json:"ate"`
	SaldoAnterior string         `json:"saldo_anterior" doc:"Saldo no fim do dia anterior ao início do período"`
	TotalDebitos  string         `json:"total_debitos"`
	TotalCreditos string         `json:"total_creditos"`
	SaldoFinal    string         `json:"saldo_final"`
	Vencido       string         `json:"vencido" doc:"O que já venceu e continua em aberto hoje"`
	Limite        *ExtratoLimite `json:"limite" doc:"Só no cliente"`
	Emails        []string       `json:"emails" doc:"E-mails cadastrados da pessoa: o extrato só pode ser enviado a um deles" sensivel:"contato"`
	Nota          string         `json:"nota"`
	Linhas        []ExtratoLinha `json:"linhas"`
}

type ExtratoPessoaInput struct {
	De  string `json:"de,omitempty" query:"de" required:"false" doc:"AAAA-MM-DD; padrão: 90 dias antes do fim"`
	Ate string `json:"ate,omitempty" query:"ate" required:"false" doc:"AAAA-MM-DD; padrão: hoje"`
}

// EnvioExtrato é o resultado do envio por e-mail.
type EnvioExtrato struct {
	Enviado  bool   `json:"enviado"`
	Para     string `json:"para" sensivel:"contato"`
	SemEmail bool   `json:"sem_email" doc:"O envio de e-mail não está configurado neste ambiente"`
}

// EnvioExtratoInput: o extrato só vai a e-mail cadastrado na pessoa (nunca a um endereço livre).
type EnvioExtratoInput struct {
	De   string `json:"de,omitempty" required:"false" doc:"AAAA-MM-DD; padrão: 90 dias antes do fim"`
	Ate  string `json:"ate,omitempty" required:"false" doc:"AAAA-MM-DD; padrão: hoje"`
	Para string `json:"para,omitempty" required:"false" maxLength:"200" doc:"Um dos e-mails cadastrados da pessoa (vazio: o principal). Outro endereço é recusado"`
}

const extratoMaxDias = 1830

// Tetos do e-mail de extrato, por hora: por cadastro e por usuário (ou chave de API) na empresa.
const (
	ExtratosPorPessoaHora  = 5
	ExtratosPorUsuarioHora = 20
)

// verExtrato confere as permissões de ver o cadastro e o financeiro do papel; editar exige também editar o lado do lançamento.
func verExtrato(ctx context.Context, papel string, editar bool) (string, error) {
	tipo, cad := Receber, "cadastros.clientes.ver"
	if papel == "fornecedor" {
		tipo, cad = Pagar, "cadastros.fornecedores.ver"
	}
	if err := perms.Require(ctx, cad); err != nil {
		return "", err
	}
	acao := "ver"
	if editar {
		acao = "editar"
	}
	return tipo, exigir(ctx, tipo, acao)
}

// exigirAlgumExtrato recusa (403) quem não poderia ver o extrato de nenhum dos dois papéis, antes de olhar o cadastro:
// assim o 403 não revela se o id existe.
func exigirAlgumExtrato(ctx context.Context) error {
	for _, papel := range []string{"cliente", "fornecedor"} {
		if _, err := verExtrato(ctx, papel, false); err == nil {
			return nil
		}
	}
	_, err := verExtrato(ctx, "cliente", false)
	return err
}

func periodoExtrato(in ExtratoPessoaInput) (time.Time, time.Time, error) {
	f := apperr.Fields{}
	ate, _ := br.DataISO(br.Hoje())
	var de time.Time
	if strings.TrimSpace(in.Ate) != "" {
		var ok bool
		if ate, ok = br.DataISO(in.Ate); !ok {
			f.Add("ate", "Informe a data final como AAAA-MM-DD.")
		}
	}
	if strings.TrimSpace(in.De) != "" {
		var ok bool
		if de, ok = br.DataISO(in.De); !ok {
			f.Add("de", "Informe a data inicial como AAAA-MM-DD.")
		}
	} else {
		de = ate.AddDate(0, 0, -90)
	}
	if err := f.Err(); err != nil {
		return de, ate, err
	}
	if de.After(ate) {
		f.Add("de", "A data inicial não pode ser depois da final.")
	} else if ate.Sub(de) > extratoMaxDias*24*time.Hour {
		f.Add("de", "O período máximo do extrato é de 5 anos.")
	}
	return de, ate, f.Err()
}

// ExtratoDaPessoa monta o extrato de um cliente ou fornecedor no período.
func (s *Service) ExtratoDaPessoa(ctx context.Context, pessoaID uuid.UUID, in ExtratoPessoaInput) (ExtratoPessoa, error) {
	return s.extrato(ctx, pessoaID, in, false)
}

func (s *Service) extrato(ctx context.Context, pessoaID uuid.UUID, in ExtratoPessoaInput, editar bool) (ExtratoPessoa, error) {
	var out ExtratoPessoa
	if err := exigirAlgumExtrato(ctx); err != nil {
		return out, err
	}
	de, ate, err := periodoExtrato(in)
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var papel string
		err := tx.QueryRow(ctx, `SELECT papel FROM pessoas WHERE id = $1 AND deleted_at IS NULL`, pessoaID).Scan(&papel)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cadastro")
		}
		if err != nil {
			return err
		}
		// papel sem extrato, ou sem a permissão dele, responde como cadastro inexistente (sem revelar que o id existe)
		if papel != "cliente" && papel != "fornecedor" {
			return apperr.InvalidMsg("O extrato existe só para cliente e fornecedor.")
		}
		tipo, err := verExtrato(ctx, papel, editar)
		if err != nil {
			// quem vê o extrato mas não pode enviar (editar) leva 403, mas só depois do escopo (PERM-05): cliente fora
			// do escopo responde 404, igual a cadastro inexistente (o 403 revelaria que o id existe)
			if _, vErr := verExtrato(ctx, papel, false); editar && vErr == nil {
				if sErr := escopoExtrato(ctx, tx, papel, pessoaID); sErr != nil {
					return sErr
				}
				return err
			}
			return apperr.NotFound("Cadastro")
		}
		if err := escopoExtrato(ctx, tx, papel, pessoaID); err != nil {
			return err
		}
		if papel == "cliente" { // REGRAS-78: tela, PDF, CSV, e-mail e MCP passam por aqui
			if err := cadastros.ExigirVerCredito(ctx); err != nil {
				return err
			}
		}
		out, err = extratoEmTx(ctx, tx, pessoaID, papel, tipo, de, ate)
		return err
	})
	return out, err
}

// escopoExtrato (PERM-05): o extrato de um cliente fora do escopo da pessoa responde como cadastro inexistente.
func escopoExtrato(ctx context.Context, tx pgx.Tx, papel string, pessoaID uuid.UUID) error {
	if papel != "cliente" {
		return nil
	}
	return acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, pessoaID, "Cadastro")
}

// eventosExtratoSQL junta as contas, as baixas e (no cliente) as devoluções e os vales da pessoa, sem tocar no saldo dos informativos.
// $1 pessoa, $2 tipo da conta (receber|pagar), $3 lojas permitidas (NULL = todas), $5 fuso. O vale gerado por uma devolução não
// repete: a própria devolução já aparece.
const eventosExtratoSQL = `WITH ev AS (
	SELECT 0 ord, 'titulo' tipo, l.competencia dia, l.numero, l.descricao, l.vencimento, (l.valor + l.juros - l.desconto) debito, 0::numeric credito, 0::numeric info, 0::numeric bjuros, 0::numeric bdesc, l.created_at ts
		FROM lancamentos l WHERE l.pessoa_id = $1 AND l.tipo = $2 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND ($3::uuid[] IS NULL OR l.loja_id = ANY($3))
	UNION ALL
	SELECT 1, 'baixa', b.data, l.numero, l.descricao, l.vencimento, 0::numeric, b.valor, 0::numeric, b.juros + b.multa, b.desconto, b.created_at
		FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
		WHERE l.pessoa_id = $1 AND l.tipo = $2 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND b.estornada_em IS NULL AND ($3::uuid[] IS NULL OR l.loja_id = ANY($3))
	UNION ALL
	SELECT 2, 'devolucao', (d.created_at AT TIME ZONE $5)::date, d.codigo, 'Devolução nº ' || d.codigo || CASE d.destino WHEN 'vale' THEN ' (em vale-compra)' ELSE ' (estorno)' END,
			NULL::date, 0::numeric, 0::numeric, d.valor, 0::numeric, 0::numeric, d.created_at
		FROM devolucoes d WHERE $2 = 'receber' AND d.cliente_id = $1 AND ($3::uuid[] IS NULL OR d.loja_id = ANY($3))
	UNION ALL
	SELECT 3, 'vale', (m.created_at AT TIME ZONE $5)::date, NULL::bigint,
			'Vale-compra ' || v.codigo || ' (' || CASE m.tipo WHEN 'credito' THEN 'crédito' WHEN 'uso' THEN 'uso' WHEN 'estorno_uso' THEN 'uso estornado' ELSE 'cancelado' END || ')',
			NULL::date, 0::numeric, 0::numeric, m.valor, 0::numeric, 0::numeric, m.created_at
		FROM vale_movimentos m JOIN vales_compra v ON v.id = m.vale_id
		WHERE $2 = 'receber' AND v.cliente_id = $1 AND $3::uuid[] IS NULL AND NOT (m.tipo = 'credito' AND m.devolucao_id IS NOT NULL))
`

func extratoEmTx(ctx context.Context, tx pgx.Tx, pessoaID uuid.UUID, papel, tipo string, de, ate time.Time) (ExtratoPessoa, error) {
	out := ExtratoPessoa{PessoaID: pessoaID, Papel: papel, De: de.Format("2006-01-02"), Ate: ate.Format("2006-01-02"), Nota: NotaExtrato, Linhas: []ExtratoLinha{}, Emails: []string{}}
	var email string
	if err := tx.QueryRow(ctx, `SELECT p.nome, coalesce(p.documento,''), coalesce(p.email,''), (SELECT nome FROM tenants LIMIT 1) FROM pessoas p WHERE p.id = $1 AND p.deleted_at IS NULL`, pessoaID).
		Scan(&out.Nome, &out.Documento, &email, &out.Empresa); err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Cadastro")
		}
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT valor FROM pessoa_contatos WHERE pessoa_id = $1 AND valor LIKE '%@%' ORDER BY ordem, id`, pessoaID)
	if err != nil {
		return out, err
	}
	candidatos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return out, err
	}
	vistos := map[string]bool{}
	for _, c := range append([]string{email}, candidatos...) {
		c = strings.TrimSpace(c)
		if texto.EmailValido(c) && !vistos[strings.ToLower(c)] {
			vistos[strings.ToLower(c)] = true
			out.Emails = append(out.Emails, c)
		}
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return out, err
	}
	var filtroLojas []uuid.UUID // nil = todas as lojas
	if restrito {
		filtroLojas = lojas
	}
	fuso := br.Fuso.String()
	var anterior decimal.Decimal
	if err := tx.QueryRow(ctx, eventosExtratoSQL+`SELECT coalesce(sum(debito - credito), 0) FROM ev WHERE dia < $4`, pessoaID, tipo, filtroLojas, de, fuso).Scan(&anterior); err != nil {
		return out, err
	}
	linhas, err := tx.Query(ctx, eventosExtratoSQL+`SELECT tipo, dia, numero, descricao, vencimento, debito, credito, info, bjuros, bdesc FROM ev WHERE dia BETWEEN $4 AND $6 ORDER BY dia, ord, numero NULLS LAST, ts`,
		pessoaID, tipo, filtroLojas, de, fuso, ate)
	if err != nil {
		return out, err
	}
	defer linhas.Close()
	saldo, debitos, creditos := anterior, decimal.Zero, decimal.Zero
	for linhas.Next() {
		var l ExtratoLinha
		var dia time.Time
		var venc *time.Time
		var deb, cred, info, jm, desc decimal.Decimal
		if err := linhas.Scan(&l.Tipo, &dia, &l.Numero, &l.Descricao, &venc, &deb, &cred, &info, &jm, &desc); err != nil {
			return out, err
		}
		if l.Tipo == "baixa" {
			l.Descricao = descricaoBaixa(tipo, l.Descricao, cred, jm, desc)
		}
		saldo = saldo.Add(deb).Sub(cred)
		debitos, creditos = debitos.Add(deb), creditos.Add(cred)
		l.Data, l.Debito, l.Credito, l.Informativo, l.Saldo = dia.Format("2006-01-02"), num.S2(deb), num.S2(cred), num.S2(info), num.S2(saldo)
		if venc != nil {
			v := venc.Format("2006-01-02")
			l.Vencimento = &v
		}
		out.Linhas = append(out.Linhas, l)
	}
	if err := linhas.Err(); err != nil {
		return out, err
	}
	out.SaldoAnterior, out.TotalDebitos, out.TotalCreditos, out.SaldoFinal = num.S2(anterior), num.S2(debitos), num.S2(creditos), num.S2(saldo)
	var vencido decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)), 0)
		FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id
		WHERE l.pessoa_id = $1 AND l.tipo = $2 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND NOT sf.quitado
			AND l.vencimento < $4::date AND ($3::uuid[] IS NULL OR l.loja_id = ANY($3))`, pessoaID, tipo, filtroLojas, br.Hoje()).Scan(&vencido); err != nil {
		return out, err
	}
	out.Vencido = num.S2(vencido)
	if papel == "cliente" {
		c, _, err := cadastros.CreditoDoLimiteVisto(ctx, tx, pessoaID, nil, lojas, restrito)
		if err != nil {
			return out, err
		}
		lim := &ExtratoLimite{EmUso: num.S2(c.EmUso), Comprometido: num.S2(c.Comprometido)}
		if c.Limite != nil {
			l := num.S2(*c.Limite)
			d := num.S2(c.Limite.Sub(c.EmUso).Sub(c.Comprometido))
			lim.Limite, lim.Disponivel = &l, &d
		}
		out.Limite = lim
	}
	return out, nil
}

// descricaoBaixa mostra na baixa o que mexeu no dinheiro além do valor que abateu a conta: juros e multa (pagos a mais) e desconto.
func descricaoBaixa(tipo, desc string, valor, jurosMulta, desconto decimal.Decimal) string {
	verbo := "recebido"
	if tipo == Pagar {
		verbo = "pago"
	}
	txt := fmt.Sprintf("Baixa (%s R$ %s", verbo, br.Moeda(num.S2(valor)))
	if jurosMulta.IsPositive() {
		txt += fmt.Sprintf(", mais juros/multa R$ %s", br.Moeda(num.S2(jurosMulta)))
	}
	if desconto.IsPositive() {
		txt += fmt.Sprintf(", desconto R$ %s", br.Moeda(num.S2(desconto)))
	}
	return txt + "): " + desc
}

// ExtratoArquivo gera o extrato em PDF ou CSV (separador ";").
func (s *Service) ExtratoArquivo(ctx context.Context, pessoaID uuid.UUID, in ExtratoPessoaInput, formato string) ([]byte, string, string, error) {
	e, err := s.ExtratoDaPessoa(ctx, pessoaID, in)
	if err != nil {
		return nil, "", "", err
	}
	nome := fmt.Sprintf("extrato-%s-%s-a-%s", slugArquivo(e.Nome), e.De, e.Ate)
	e = acesso.Moldar(ctx, e) // PERM-17: o arquivo leva o mesmo que a tela mostra
	if formato == "csv" {
		b, err := e.csv()
		return b, nome + ".csv", "text/csv; charset=utf-8", err
	}
	b, err := e.pdf()
	return b, nome + ".pdf", "application/pdf", err
}

func (e ExtratoPessoa) csv() ([]byte, error) {
	cab := []string{"Data", "Tipo", "Conta nº", "Descrição", "Vencimento", "Débito", "Crédito", "Informativo", "Saldo"}
	linhas := [][]string{{br.DataBR(e.De), "saldo_anterior", "", "Saldo anterior", "", "", "", "", br.Moeda(e.SaldoAnterior)}}
	for _, l := range e.Linhas {
		n, v := "", ""
		if l.Numero != nil {
			n = fmt.Sprint(*l.Numero)
		}
		if l.Vencimento != nil {
			v = br.DataBR(*l.Vencimento)
		}
		info := ""
		if l.Tipo == "devolucao" || l.Tipo == "vale" {
			info = br.Moeda(l.Informativo)
		}
		linhas = append(linhas, []string{br.DataBR(l.Data), l.Tipo, n, l.Descricao, v, br.Moeda(l.Debito), br.Moeda(l.Credito), info, br.Moeda(l.Saldo)})
	}
	linhas = append(linhas, []string{br.DataBR(e.Ate), "saldo_final", "", "Saldo final", "", br.Moeda(e.TotalDebitos), br.Moeda(e.TotalCreditos), "", br.Moeda(e.SaldoFinal)})
	return planilha.ToCSV(cab, linhas)
}

// pdf desenha o extrato na folha do Financeiro (a mesma do recibo e da fatura).
func (e ExtratoPessoa) pdf() ([]byte, error) {
	f := pdfkit.NovaFolha(12)
	papel, saldoRot := "cliente", "Saldo devedor do cliente"
	if e.Papel == "fornecedor" {
		papel, saldoRot = "fornecedor", "Saldo a pagar ao fornecedor"
	}
	f.Linha("B", 15, 7, "Extrato do "+papel)
	f.Linha("", 10, 5, e.Empresa)
	f.Linha("B", 11, 6, e.Nome)
	if e.Documento != "" {
		f.Linha("", 9, 5, br.FormatDoc(e.Documento))
	}
	f.Linha("", 9, 5, "Período: "+br.DataBR(e.De)+" a "+br.DataBR(e.Ate))
	f.P.Ln(3)
	par := func(rot, val string) {
		f.P.SetFont("Helvetica", "", 10)
		f.P.CellFormat(60, 5.5, f.Cod(rot), "", 0, "L", false, 0, "")
		f.P.CellFormat(35, 5.5, f.Cod("R$ "+br.Moeda(val)), "", 1, "R", false, 0, "")
	}
	par("Saldo anterior", e.SaldoAnterior)
	par("Débitos no período", e.TotalDebitos)
	par("Créditos no período", e.TotalCreditos)
	par(saldoRot, e.SaldoFinal)
	par("Vencido hoje", e.Vencido)
	if l := e.Limite; l != nil && l.Limite != nil {
		par("Limite de crédito", *l.Limite)
		par("Em uso", l.EmUso)
		par("Disponível", *l.Disponivel)
	}
	f.P.Ln(4)

	cols := []pdfkit.Coluna{{Titulo: "Data", Larg: 19, Alinha: "L"}, {Titulo: "Conta", Larg: 13, Alinha: "L"}, {Titulo: "Descrição", Larg: 62, Alinha: "L"}, {Titulo: "Venc.", Larg: 19, Alinha: "L"}, {Titulo: "Débito", Larg: 21, Alinha: "R"}, {Titulo: "Crédito", Larg: 21, Alinha: "R"}, {Titulo: "Saldo", Larg: 31, Alinha: "R"}}
	linhas := [][]string{{br.DataBR(e.De), "", "Saldo anterior", "", "", "", br.Moeda(e.SaldoAnterior)}}
	negrito := []bool{true}
	for _, l := range e.Linhas {
		conta, venc, deb, cred := "", "", "", ""
		if l.Numero != nil {
			conta = fmt.Sprintf("#%d", *l.Numero)
		}
		if l.Vencimento != nil {
			venc = br.DataBR(*l.Vencimento)
		}
		desc, saldo := l.Descricao, br.Moeda(l.Saldo)
		switch l.Tipo {
		case "devolucao", "vale":
			desc, saldo = desc+" - R$ "+br.Moeda(l.Informativo), ""
		case "titulo":
			deb = br.Moeda(l.Debito)
		case "baixa":
			cred = br.Moeda(l.Credito)
		}
		linhas = append(linhas, []string{br.DataBR(l.Data), conta, desc, venc, deb, cred, saldo})
		negrito = append(negrito, false)
	}
	linhas = append(linhas, []string{br.DataBR(e.Ate), "", "Saldo final", "", br.Moeda(e.TotalDebitos), br.Moeda(e.TotalCreditos), br.Moeda(e.SaldoFinal)})
	negrito = append(negrito, true)
	f.Tabela(cols, linhas, negrito)
	f.P.Ln(4)
	f.P.SetFont("Helvetica", "I", 8)
	f.P.MultiCell(0, 4, f.Cod(e.Nota), "", "L", false)
	return f.Bytes()
}

// EnviarExtratoPessoa manda o extrato em PDF por e-mail a um e-mail cadastrado da pessoa (nunca a um endereço livre). Enviar é uma
// ação: exige editar o lado do financeiro, como o recibo e a fatura. Limites por cadastro e por usuário; o envio entra no histórico da pessoa.
func (s *Service) EnviarExtratoPessoa(ctx context.Context, pessoaID uuid.UUID, in EnvioExtratoInput) (EnvioExtrato, error) {
	e, err := s.extrato(ctx, pessoaID, ExtratoPessoaInput{De: in.De, Ate: in.Ate}, true)
	if err != nil {
		return EnvioExtrato{}, err
	}
	out := EnvioExtrato{}
	para := strings.TrimSpace(in.Para)
	if len(e.Emails) == 0 {
		return out, apperr.Invalid(map[string]string{"para": "O cadastro não tem e-mail. Cadastre um para enviar o extrato."})
	}
	if para == "" {
		para = e.Emails[0]
	}
	permitido := false
	for _, c := range e.Emails {
		permitido = permitido || strings.EqualFold(c, para)
	}
	if !permitido {
		return out, apperr.Invalid(map[string]string{"para": "O extrato só pode ser enviado a um e-mail cadastrado da pessoa."})
	}
	out.Para = para
	if err := s.limitarEnvioChaves(ctx, pessoaID.String(), s.extratosPessoa, s.extratosUser, "Este cadastro"); err != nil {
		return out, err
	}
	envio, err := mailer.Preparar(ctx, s.mail)
	if err != nil {
		return out, apperr.Conflict(err.Error())
	}
	if envio == nil || !envio.Ativo() {
		out.SemEmail = true
		return out, nil
	}
	visto := acesso.Moldar(ctx, e) // PERM-17: o anexo sai como quem envia vê; os destinatários já foram conferidos acima
	pdf, err := visto.pdf()
	if err != nil {
		return out, err
	}
	corpo := fmt.Sprintf("Olá, %s.\n\nSegue em anexo o extrato do período de %s a %s, com o saldo de R$ %s em %s.\n\nAtenciosamente,\n%s",
		e.Nome, br.DataBR(e.De), br.DataBR(e.Ate), br.Moeda(e.SaldoFinal), br.DataBR(e.Ate), e.Empresa)
	assunto := "Extrato de " + br.DataBR(e.De) + " a " + br.DataBR(e.Ate) + " - " + e.Empresa
	msg := mailer.Msg{Para: para, Assunto: assunto, Corpo: corpo, Anexos: []mailer.Anexo{{Nome: "extrato-" + e.De + "-a-" + e.Ate + ".pdf", Tipo: "application/pdf", Dados: pdf}}}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, authctx.Atual(ctx).LojaID, msg)
		return nil
	}); err != nil {
		return out, err
	}
	erroEnvio := envio.Enviar(ctx, msg)
	// o registro vai em transação própria: o e-mail já saiu (ou falhou) e isso não pode ser desfeito pelo registro
	bg := context.WithoutCancel(ctx)
	acao, dados := "extrato_enviado", map[string]any{"para": para, "de": e.De, "ate": e.Ate}
	if erroEnvio != nil {
		acao, dados["erro"] = "extrato_falhou", erroEnvio.Error()
	}
	if err := s.db.Tx(bg, func(tx pgx.Tx) error { return audit.Log(bg, tx, e.Papel, pessoaID, acao, dados) }); err != nil {
		slog.ErrorContext(bg, "financeiro: não gravou o envio do extrato no histórico", "pessoa", pessoaID, "erro", err)
	}
	if erroEnvio != nil {
		return out, apperr.InvalidMsg("Não foi possível enviar o e-mail: " + erroEnvio.Error())
	}
	out.Enviado = true
	return out, nil
}

func slugArquivo(nome string) string {
	out := br.SlugArquivo(nome)
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	if out == "" {
		return "pessoa"
	}
	return out
}
