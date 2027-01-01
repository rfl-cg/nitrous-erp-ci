package contabilidade

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Regenerar um mês antigo NÃO recalcula os meses seguintes: o saldo de crédito levado ao mês N+1 vem da última geração sem bloqueio
// de N (o resumo guardado). Se N for regerado, gere de novo os meses posteriores, em ordem (ver docs/modulos/contabilidade.md §12).
//
// CT-05: EFD Contribuições (PIS/Pasep e Cofins) da pessoa jurídica no Lucro Real, regime não cumulativo. O arquivo é por empresa (CNPJ da
// matriz) e leva todas as lojas com CNPJ. Mesmo desenho do SPED ICMS/IPI: coletar → validar → gerar → guardar com hash. O Nitrous só gera.

// ContabRegraF100 diz que uma categoria do plano de contas (pagamentos) gera crédito de PIS/Cofins no bloco F (aluguel, energia, frete na
// venda, arrendamento etc.), com a natureza da base de cálculo da Tabela 4.3.7.
type ContabRegraF100 struct {
	PlanoContaID uuid.UUID `json:"plano_conta_id" doc:"Categoria do plano de contas (pagamentos) que gera o crédito"`
	NatBCCred    string    `json:"nat_bc_cred" pattern:"^(0[1-9]|1[0-8])$" doc:"Natureza da base do crédito (Tabela 4.3.7): 04 energia, 05 aluguel de prédios, 06 aluguel de máquinas, 07 armazenagem e frete na venda, 08 arrendamento mercantil, 13 outras"`
	CodCta       string    `json:"cod_cta,omitempty" required:"false" maxLength:"60" doc:"Conta contábil do contador; vazio: a conta de despesas do pedido"`
}

// ContabParamsContrib é o pedido da EFD Contribuições.
type ContabParamsContrib struct {
	Competencia      string            `json:"competencia" pattern:"^\\d{4}-\\d{2}$" jsonschema:"mês da apuração, AAAA-MM"`
	CodRecPIS        string            `json:"cod_rec_pis,omitempty" required:"false" pattern:"^(\\d{6})?$" doc:"Código de receita da DCTF do PIS não cumulativo (6 dígitos); vazio: 691201" jsonschema:"Código de receita da DCTF do PIS não cumulativo (6 dígitos); vazio: 691201"`
	CodRecCofins     string            `json:"cod_rec_cofins,omitempty" required:"false" pattern:"^(\\d{6})?$" doc:"Código de receita da DCTF da Cofins não cumulativa (6 dígitos); vazio: 585601" jsonschema:"Código de receita da DCTF da Cofins não cumulativa (6 dígitos); vazio: 585601"`
	ContaReceita     string            `json:"conta_receita,omitempty" required:"false" maxLength:"60" doc:"COD_CTA da receita de vendas no plano do contador (obrigatório para quem tem ECD)" jsonschema:"COD_CTA da receita de vendas no plano do contador (obrigatório para quem tem ECD)"`
	ContaServicos    string            `json:"conta_servicos,omitempty" required:"false" maxLength:"60" doc:"COD_CTA da receita de serviços" jsonschema:"COD_CTA da receita de serviços"`
	ContaCompras     string            `json:"conta_compras,omitempty" required:"false" maxLength:"60" doc:"COD_CTA das compras de mercadorias para revenda" jsonschema:"COD_CTA das compras de mercadorias para revenda"`
	ContaDespesa     string            `json:"conta_despesa,omitempty" required:"false" maxLength:"60" doc:"COD_CTA padrão das despesas com crédito (bloco F)" jsonschema:"COD_CTA padrão das despesas com crédito (bloco F)"`
	NaturezasReceita map[string]string `json:"naturezas_receita,omitempty" required:"false" doc:"CST → natureza da receita (NAT_REC, Tabelas 4.3.10 a 4.3.17) das receitas não tributadas (04, 06, 07, 08, 09)" jsonschema:"CST → natureza da receita (NAT_REC, Tabelas 4.3.10 a 4.3.17) das receitas não tributadas (04, 06, 07, 08, 09)"`
	RegrasF100       []ContabRegraF100 `json:"regras_f100,omitempty" maxItems:"200" required:"false" doc:"Categorias que geram crédito no bloco F. Informadas, substituem as armazenadas (valem nos meses seguintes)" jsonschema:"Categorias que geram crédito no bloco F. Informadas, substituem as armazenadas (valem nos meses seguintes)"`
}

type coletadoContrib struct {
	entrada   sped.EntradaContrib
	pendentes []sped.PendenciaSPED
	regras    []ContabRegraF100
	avisos    map[string]int
}

func (c *coletadoContrib) aviso(cod, texto string) {
	c.pendentes = append(c.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: cod, Texto: texto})
}

// ChecarContribuicoes roda a coleta, a validação e a apuração sem guardar arquivo.
func (s *Service) ChecarContribuicoes(ctx context.Context, in ContabParamsContrib) (ContabGeracao, error) {
	return s.contrib(ctx, in, false)
}

// GerarContribuicoes monta a EFD Contribuições do mês. Pendências bloqueantes impedem o arquivo; sem elas o arquivo vai ao
// armazenamento com o hash e a versão do leiaute. O Nitrous nunca transmite.
func (s *Service) GerarContribuicoes(ctx context.Context, in ContabParamsContrib) (ContabGeracao, error) {
	return s.contrib(ctx, in, true)
}

func (s *Service) contrib(ctx context.Context, in ContabParamsContrib, gravar bool) (ContabGeracao, error) {
	if f := (apperr.Fields{}); !texto.CabeLista(f, "regras_f100", len(in.RegrasF100), texto.MaxLinhasFilho, "A lista de regras") {
		return ContabGeracao{}, f.Err()
	}
	return gerarArquivoSPED(ctx, s, s.especificacaoContrib(in), gravar)
}

// especificacaoContrib é o que a EFD Contribuições tem de seu no roteiro de gerar_sped.go: vale para a empresa toda (sem loja),
// confere o financeiro de quem só vê as notas e guarda as regras do F100 junto com o registro.
func (s *Service) especificacaoContrib(in ContabParamsContrib) especificacaoSPED {
	return especificacaoSPED{
		tipo: "sped_contribuicoes", nomeArquivo: "EFD_CONTRIBUICOES", auditoria: "efd_contribuicoes_gerada", competencia: in.Competencia,
		msgNotas: "Para a EFD Contribuições a empresa precisa liberar também a leitura das notas fiscais.",
		versao:   sped.VersaoLeiauteContrib,
		// o bloco F traz lançamentos do financeiro (descrição e valor): quem só vê as notas não confere a EFD Contribuições
		conferir: func(p authctx.Principal) error {
			if !p.Can(EscArquivos) && !p.Can(EscFinanceiro) {
				return apperr.Forbidden("Para conferir a EFD Contribuições a empresa precisa liberar também a leitura do financeiro.")
			}
			return nil
		},
		preparar: func(context.Context) error {
			if mes, err := s.mesDe(in.Competencia); err == nil && fiscal.PISCOFINSExtinto(mes) {
				return apperr.InvalidMsg(msgContribExtinta)
			}
			return nil
		},
		coletar: func(ctx context.Context, tx pgx.Tx, mes time.Time, ct contadorDados) (parteSPED, error) {
			col, err := s.coletarContrib(ctx, tx, mes, in, ct)
			if err != nil {
				return parteSPED{}, err
			}
			return parteContrib(col), nil
		},
		aposGravar: func(ctx context.Context, tx pgx.Tx) error {
			if len(in.RegrasF100) == 0 {
				return nil
			}
			return guardarRegras(ctx, tx, in.RegrasF100)
		},
	}
}

// msgContribExtinta recusa a EFD Contribuições de competência a partir de 2027 (V27-01): não há mais contribuição a apurar.
const msgContribExtinta = "O PIS e a Cofins foram extintos em 1º/01/2027 (EC 132/2023), então o Nitrous não gera a EFD Contribuições de janeiro de 2027 em diante. Os créditos não usados até 31/12/2026 continuam válidos para abater a CBS e precisam estar na escrituração até dezembro de 2026 (LC 214/2025, art. 378)."

// parteContrib valida o que a coleta trouxe e devolve o que o roteiro precisa; o arquivo só se gera na hora de usá-lo.
func parteContrib(col coletadoContrib) parteSPED {
	return parteSPED{
		pendencias: append(sped.ValidarContrib(col.entrada), col.pendentes...), documentos: len(col.entrada.Docs), cnpj: col.entrada.Matriz.CNPJ,
		gerar: func() arquivoSPED {
			r := sped.GerarContrib(col.entrada)
			ap := r.Apuracao
			return arquivoSPED{Conteudo: r.Conteudo, SHA256: r.SHA256, Linhas: len(r.Linhas), Contagem: r.Contagem, Resumo: map[string]any{
				"servicos": len(col.entrada.Servicos), "operacoes_f100": len(col.entrada.F100),
				"pis_contribuicao": ap.PIS.Contribuicao.StringFixed(2), "pis_credito": ap.PIS.Credito.StringFixed(2), "pis_credito_anterior": ap.PIS.CreditoAnterior.StringFixed(2), "pis_recolher": ap.PIS.Recolher.StringFixed(2),
				"cofins_contribuicao": ap.Cofins.Contribuicao.StringFixed(2), "cofins_credito": ap.Cofins.Credito.StringFixed(2), "cofins_credito_anterior": ap.Cofins.CreditoAnterior.StringFixed(2), "cofins_recolher": ap.Cofins.Recolher.StringFixed(2),
				"receita_nao_tributada": ap.PIS.ReceitaNaoTrib.StringFixed(2), "saldos_pis": semNil(ap.PIS.Saldos), "saldos_cofins": semNil(ap.Cofins.Saldos),
			}}
		},
	}
}

func semNil[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func guardarRegras(ctx context.Context, tx pgx.Tx, regras []ContabRegraF100) error {
	if _, err := tx.Exec(ctx, `DELETE FROM contab_contrib_regras`); err != nil {
		return err
	}
	for _, r := range regras {
		if _, err := tx.Exec(ctx, `INSERT INTO contab_contrib_regras (id, tenant_id, plano_conta_id, nat_bc_cred, cod_cta) VALUES ($1, app_tenant(), $2, $3, $4)
			ON CONFLICT (tenant_id, plano_conta_id) DO UPDATE SET nat_bc_cred = EXCLUDED.nat_bc_cred, cod_cta = EXCLUDED.cod_cta`, uuid.Must(uuid.NewV7()), r.PlanoContaID, r.NatBCCred, strings.TrimSpace(r.CodCta)); err != nil {
			return err
		}
	}
	return nil
}

// RegrasContribuicoes devolve as categorias guardadas para o bloco F (para a tela preencher o formulário).
func (s *Service) RegrasContribuicoes(ctx context.Context) ([]ContabRegraF100, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return nil, err
	}
	var out []ContabRegraF100
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerRegras(ctx, tx)
		return err
	})
	return out, err
}

func lerRegras(ctx context.Context, tx pgx.Tx) ([]ContabRegraF100, error) {
	rows, err := tx.Query(ctx, `SELECT plano_conta_id, nat_bc_cred, cod_cta FROM contab_contrib_regras ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContabRegraF100, error) {
		var x ContabRegraF100
		return x, r.Scan(&x.PlanoContaID, &x.NatBCCred, &x.CodCta)
	})
	if out == nil {
		out = []ContabRegraF100{}
	}
	return out, err
}

// CategoriaPagamento é uma categoria do plano de contas que pode gerar crédito no bloco F.
type ContabCategoria struct {
	ID     uuid.UUID `json:"id"`
	Codigo string    `json:"codigo"`
	Nome   string    `json:"nome"`
}

// CategoriasContribuicoes lista as categorias de pagamento (nível analítico) do plano de contas para escolher as do bloco F.
func (s *Service) CategoriasContribuicoes(ctx context.Context) ([]ContabCategoria, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, EscFinanceiro); err != nil {
		return nil, apperr.Forbidden("A empresa não liberou a leitura do financeiro (plano de contas).")
	}
	var out []ContabCategoria
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, codigo, nome FROM plano_contas WHERE movimentacao = 'pagamento' AND ativo AND nivel = 3 ORDER BY codigo`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContabCategoria, error) {
			var x ContabCategoria
			return x, r.Scan(&x.ID, &x.Codigo, &x.Nome)
		})
		return err
	})
	if out == nil {
		out = []ContabCategoria{}
	}
	return out, err
}

// cfopReceita: CFOP de saída que representa receita de venda (x.1xx, x.4xx de ST e x.6xx), sem as transferências (x.15x). Remessas,
// devoluções de compra, bonificações etc. não são receita e ficam de fora do arquivo.
func cfopReceita(c string) bool {
	if len(c) != 4 || (c[0] != '5' && c[0] != '6' && c[0] != '7') {
		return false
	}
	switch c[1] {
	case '1':
		return c[2] != '5'
	case '4', '6':
		return true
	}
	return false
}

func cstCompra(cstFornecedor string) string {
	switch cstFornecedor {
	case "04", "05":
		return "70"
	case "06":
		return "73"
	case "07":
		return "71"
	case "08":
		return "74"
	case "09":
		return "72"
	}
	return "98"
}

var (
	pctPIS    = sped.AliqPIS
	pctCofins = sped.AliqCofins
	cem       = decimal.NewFromInt(100)
)

func pct(base, aliq decimal.Decimal) decimal.Decimal { return base.Mul(aliq).Div(cem).Round(2) }

func (s *Service) coletarContrib(ctx context.Context, tx pgx.Tx, mes time.Time, in ContabParamsContrib, c contadorDados) (coletadoContrib, error) {
	var out coletadoContrib
	out.avisos = map[string]int{}
	ini, fim := mes, br.FimMes(mes)
	ini2, fim2 := ini.Format("2006-01-02"), fim.Format("2006-01-02")
	lojasOK, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return out, err
	}
	if !todas {
		_ = lojasOK
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "vinculo_lojas", Texto: "O vínculo está limitado a algumas lojas: a EFD Contribuições é da empresa inteira (todas as lojas com CNPJ). A empresa precisa liberar todas as lojas."})
	}
	// ---- lojas (0140) e matriz (0000) ----
	type lojaLinha struct {
		id                           uuid.UUID
		nome, razao, cnpj, ie, im    string
		codMun, uf, fone, email, cep string
		crt                          int16
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.nome, coalesce(l.razao_social, ''), coalesce(l.cnpj, ''), coalesce(f.ie, ''), coalesce(f.im, ''), coalesce(f.codigo_municipio, ''), coalesce(f.uf, ''), coalesce(f.telefone, ''), coalesce(f.email, ''), coalesce(f.cep, ''), coalesce(f.crt, 0)
		FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.ativo ORDER BY l.created_at, l.id`)
	if err != nil {
		return out, err
	}
	var lojas []lojaLinha
	cnpjDe := map[uuid.UUID]string{}
	for rows.Next() {
		var l lojaLinha
		if err := rows.Scan(&l.id, &l.nome, &l.razao, &l.cnpj, &l.ie, &l.im, &l.codMun, &l.uf, &l.fone, &l.email, &l.cep, &l.crt); err != nil {
			rows.Close()
			return out, err
		}
		l.cnpj = br.Doc(l.cnpj)
		l.codMun = br.Digits(l.codMun)
		lojas = append(lojas, l)
		cnpjDe[l.id] = l.cnpj
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	var matriz *lojaLinha
	for i := range lojas {
		l := &lojas[i]
		if l.cnpj == "" {
			continue
		}
		if len(l.cnpj) == 14 && l.cnpj[8:12] == "0001" {
			matriz = l
			break
		}
		if matriz == nil {
			matriz = l
		}
	}
	e := sped.EntradaContrib{Ini: ini, Fim: fim}
	if matriz != nil {
		e.Matriz = sped.Estabelecimento{Nome: strings.TrimSpace(texto.PrimeiroSemAparar(matriz.razao, matriz.nome)), CNPJ: matriz.cnpj, UF: matriz.uf, CodMun: matriz.codMun}
		raiz := ""
		if len(matriz.cnpj) == 14 {
			raiz = matriz.cnpj[:8]
		}
		for _, l := range lojas {
			if l.cnpj == "" {
				continue
			}
			if raiz != "" && len(l.cnpj) == 14 && l.cnpj[:8] != raiz {
				out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "cnpj_raiz", Texto: "A loja tem CNPJ de outra pessoa jurídica (raiz diferente da matriz): a EFD Contribuições é de uma pessoa jurídica só.", Referencia: l.nome})
				continue
			}
			e.Estabs = append(e.Estabs, sped.ContribEstab{CNPJ: l.cnpj, Nome: strings.TrimSpace(texto.PrimeiroSemAparar(l.razao, l.nome)), UF: l.uf, IE: br.Digits(l.ie), CodMun: l.codMun, IM: br.Digits(l.im)})
		}
	}
	e.Contador = sped.Contador{Nome: c.nome, CPF: br.Digits(c.cpf), CRC: c.crc, CNPJ: br.Doc(c.cnpj), Fone: br.Digits(c.fone), Email: c.email}
	e.Params.CodRecPIS, e.Params.CodRecCofins = texto.PrimeiroSemAparar(in.CodRecPIS, "691201"), texto.PrimeiroSemAparar(in.CodRecCofins, "585601")
	e.Params.NatRec = in.NaturezasReceita
	e.Params.Contas = sped.ContribContas{Receita: strings.TrimSpace(in.ContaReceita), Servicos: strings.TrimSpace(texto.PrimeiroSemAparar(in.ContaServicos, in.ContaReceita)), Compras: strings.TrimSpace(in.ContaCompras), Despesa: strings.TrimSpace(in.ContaDespesa)}
	// contas do de-para (CT-06) entram quando o pedido não trouxe a conta
	mapa, err := carregarDePara(ctx, tx)
	if err != nil {
		return out, err
	}
	ap := func(chave string) string { return mapa.apoio[chave].Cod }
	cc := &e.Params.Contas
	cc.Receita, cc.Servicos = texto.PrimeiroSemAparar(cc.Receita, ap("receita_vendas")), texto.PrimeiroSemAparar(cc.Servicos, ap("receita_servicos"), cc.Receita)
	cc.Compras, cc.Despesa = texto.PrimeiroSemAparar(cc.Compras, ap("compras_estoque")), texto.PrimeiroSemAparar(cc.Despesa, ap("despesas_credito"))
	semCNPJ := func(loja uuid.UUID, ref string) string {
		cnpj := cnpjDe[loja]
		if cnpj == "" {
			out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "loja_sem_cnpj", Texto: "Há documentos de uma loja sem CNPJ: cadastre o CNPJ da loja.", Referencia: ref})
		}
		return cnpj
	}

	partes := participantes{}
	prods := map[string]sped.Produto{}

	// ---- notas emitidas (saídas e devoluções de venda) ----
	rows, err = tx.Query(ctx, `SELECT id, loja_id, modelo::int, serie, numero, status, tipo_operacao::int, coalesce(chave, ''),
			(emissao AT TIME ZONE 'America/Sao_Paulo')::date, (coalesce(data_saida, emissao) AT TIME ZONE 'America/Sao_Paulo')::date, coalesce(destinatario, '{}'::jsonb), total, total_produtos, total_desconto,
			total_frete, total_seguro, total_outras, total_bc_icms, total_icms, total_bc_st, total_st, total_ipi, total_pis, total_cofins,
			finalidade::int, devolucao_venda_id IS NOT NULL, devolucao_compra_id IS NOT NULL
		FROM notas_fiscais WHERE deleted_at IS NULL AND ambiente = 1 AND modelo IN (55, 65) AND status IN ('autorizada', 'cancelada', 'denegada')
			AND emissao >= $1::date AND emissao < $2::date + 1 ORDER BY loja_id, modelo, serie, numero`, ini2, fim2)
	if err != nil {
		return out, err
	}
	type notaLinha struct {
		id   uuid.UUID
		loja uuid.UUID
		doc  sped.ContribDoc
		dest destJSON
		dev  bool
		devC bool
		fin  int
	}
	var notas []notaLinha
	for rows.Next() {
		var n notaLinha
		var l linhaNotaSPED
		if err := l.ler(rows, []any{&n.id, &n.loja}, &n.fin, &n.dev, &n.devC); err != nil {
			rows.Close()
			return out, err
		}
		n.dest, n.doc = l.dest, docDaNota(l).contrib()
		n.doc.Devolucao = n.dev
		notas = append(notas, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, n := range notas {
		d := n.doc
		ref := fmt.Sprintf("%s/%s", d.Num, d.Ser)
		if d.Oper == "0" && !n.dev {
			out.avisos["entrada_propria"]++
			continue
		}
		if d.Oper == "1" && n.devC {
			out.avisos["devolucao_compra"]++
			continue
		}
		d.CNPJ = semCNPJ(n.loja, ref)
		if d.Sit != "00" {
			// documento cancelado ou denegado: só o C100 sem filhos (saídas; as entradas de devolução não têm o que cancelar aqui)
			if d.Oper == "1" {
				out.entrada.Docs = append(out.entrada.Docs, d)
			}
			continue
		}
		itens, err := s.itensDaNota(ctx, tx, n.id, 3, prods)
		if err != nil {
			return out, err
		}
		var ci []sped.ContribItem
		for _, it := range itens {
			x := paraContrib(it)
			if d.Oper == "1" {
				if !cfopReceita(it.CFOP) {
					out.avisos["item_sem_receita"]++
					continue
				}
			} else {
				// devolução de venda: crédito (NAT 12) só se a venda foi tributada
				if (it.CSTPIS == "01" || it.CSTPIS == "02" || it.CSTPIS == "50") && (it.CSTCofins == "01" || it.CSTCofins == "02" || it.CSTCofins == "50") {
					base := it.VlItem.Sub(it.VlDesc).Sub(it.Vl)
					if it.BCPIS.IsPositive() {
						base = it.BCPIS
					}
					x.CSTPIS, x.CSTCofins = "50", "50"
					x.BCPIS, x.BCCofins, x.AliqPIS, x.AliqCof = base, base, pctPIS, pctCofins
					x.VlPIS, x.VlCofins = pct(base, pctPIS), pct(base, pctCofins)
				} else {
					x.CSTPIS, x.CSTCofins = "98", "98"
					x.BCPIS, x.BCCofins, x.AliqPIS, x.AliqCof, x.VlPIS, x.VlCofins = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
					out.avisos["devolucao_nao_tributada"]++
				}
			}
			ci = append(ci, x)
		}
		if len(ci) == 0 {
			out.avisos["nota_sem_receita"]++
			continue
		}
		if d.Oper == "0" && !temCredito(ci) {
			continue
		}
		d.Itens = ci
		if n.dest.Documento != "" && d.Mod == "55" {
			p, cod := deDestinatario(n.dest)
			partes.add(p)
			d.CodPart = cod
		}
		out.entrada.Docs = append(out.entrada.Docs, d)
	}

	// ---- notas de compra (entradas com XML): crédito por aquisição para revenda ----
	rows, err = tx.Query(ctx, `SELECT chave, numero, serie, emissao, fornecedor_documento, fornecedor_nome, valor_total, xml, loja_id FROM notas_compras
		WHERE deleted_at IS NULL AND tipo = 'nfe' AND emissao >= $1::date AND emissao <= $2::date ORDER BY emissao, chave`, ini2, fim2)
	if err != nil {
		return out, err
	}
	type compraLinha struct {
		chave, numero, serie, fdoc, fnome, xml string
		emissao                                time.Time
		total                                  decimal.Decimal
		loja                                   uuid.UUID
	}
	var compras []compraLinha
	for rows.Next() {
		var x compraLinha
		if err := rows.Scan(&x.chave, &x.numero, &x.serie, &x.emissao, &x.fdoc, &x.fnome, &x.total, &x.xml, &x.loja); err != nil {
			rows.Close()
			return out, err
		}
		compras = append(compras, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	chaves := make([]string, 0, len(compras))
	for _, x := range compras {
		chaves = append(chaves, x.chave)
	}
	marcas, err := linhasMarcadas(ctx, tx, chaves)
	if err != nil {
		return out, err
	}
	var linhasSemCredito, linhasDoAtivo int
	semLigacao := avisosSemLigacao{imposto: "PIS/Cofins"}
	var creditoFora decimal.Decimal
	for _, x := range compras {
		m := marcas[x.chave]
		semLigacao.somar(m)
		if strings.TrimSpace(x.xml) == "" {
			out.avisos["compra_sem_xml"]++
			continue
		}
		nfe, err := lerNFe(x.xml)
		if err != nil || nfe == nil {
			out.avisos["compra_sem_xml"]++
			continue
		}
		em := nfe.InfNFe.Emit
		part := deEmitente(em, x.fdoc, x.fnome)
		d := sped.ContribDoc{CNPJ: semCNPJ(x.loja, x.numero), Oper: "0", Emit: "1", CodPart: part.Cod, Mod: "55", Sit: "00", Ser: strings.TrimSpace(x.serie), Num: strings.TrimSpace(x.numero), Chave: x.chave, DtDoc: x.emissao, DtES: x.emissao, VlDoc: x.total, VlMerc: x.total, IndFrt: "9"}
		if t := nfe.InfNFe.Total.ICMSTot; t.VNF != "" {
			d.VlDoc, d.VlMerc, d.VlDesc = num.DecOuZero(t.VNF), num.DecOuZero(t.VProd), num.DecOuZero(t.VDesc)
			d.VlFrt, d.VlSeg, d.VlOut = num.DecOuZero(t.VFrete), num.DecOuZero(t.VSeg), num.DecOuZero(t.VOutro)
			d.BCICMS, d.ICMS, d.BCST, d.ST, d.IPI = num.DecOuZero(t.VBC), num.DecOuZero(t.VICMS), num.DecOuZero(t.VBCST), num.DecOuZero(t.VST), num.DecOuZero(t.VIPI)
		}
		if nfe.InfNFe.Transp.ModFrete != "" {
			d.IndFrt = nfe.InfNFe.Transp.ModFrete
		}
		itens, err := s.itensDaEntrada(ctx, tx, nfe, 3, prods, m)
		if err != nil {
			return out, err
		}
		semCreditoNoCabecalho(&d.BCICMS, &d.ICMS, itens)
		var ci []sped.ContribItem
		simples := em.CRT == "1" || em.CRT == "2" // Simples Nacional (CRT 1) ou excesso de sublimite (CRT 2): PIS/Cofins pelo Simples
		for i, it := range itens {
			x := paraContrib(it)
			supPIS, supCof := it.CSTPIS, it.CSTCofins
			ncm := ""
			if i < len(nfe.InfNFe.Det) {
				ncm = nfe.InfNFe.Det[i].Prod.NCM
			}
			credita, motivo := sped.CreditoCompra(ncm, supPIS, supCof, it.AliqPIS, it.AliqCofins, simples)
			if it.UsoConsumo {
				// uso e consumo: CST 70 (aquisição sem direito a crédito). O aviso diz o que a linha creditaria sem a marca.
				linhasSemCredito++
				if credita {
					base := decimal.Max(it.VlItem.Sub(it.VlDesc).Add(it.VlIPI).Add(it.VlST).Sub(it.ICMSSemCredito), decimal.Zero)
					creditoFora = creditoFora.Add(pct(base, pctPIS)).Add(pct(base, pctCofins))
				}
				semCreditoPISCofins(&x)
				ci = append(ci, x)
				continue
			}
			if it.Ativo {
				// ativo: o crédito, quando houver, é de F120 ou F130; no C170 vai com CST 98 (Guia EFD-Contribuições, C170)
				linhasDoAtivo++
				semCreditoPISCofins(&x)
				x.CSTPIS, x.CSTCofins = "98", "98"
				ci = append(ci, x)
				continue
			}
			credita = credita && sped.NatBCCred(it.CFOP) != ""
			if credita && simples {
				out.avisos["credito_simples"]++
			}
			if !credita && (motivo == sped.SemCreditoMonofasico || motivo == sped.SemCreditoAliquotaMaior) {
				// produto monofásico ou fornecedor com incidência concentrada: sem crédito (CST 70: aquisição sem direito a crédito)
				out.avisos["compra_monofasica"]++
				semCreditoPISCofins(&x)
				ci = append(ci, x)
				continue
			}
			if credita {
				base := it.VlItem.Sub(it.VlDesc).Add(it.VlIPI).Add(it.VlST).Sub(it.Vl)
				if base.IsNegative() {
					base = decimal.Zero
				}
				x.CSTPIS, x.CSTCofins = "50", "50"
				x.BCPIS, x.BCCofins, x.AliqPIS, x.AliqCof = base, base, pctPIS, pctCofins
				x.VlPIS, x.VlCofins = pct(base, pctPIS), pct(base, pctCofins)
			} else {
				x.CSTPIS, x.CSTCofins = cstCompra(supPIS), cstCompra(supCof)
				x.BCPIS, x.BCCofins, x.AliqPIS, x.AliqCof, x.VlPIS, x.VlCofins = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
				if supPIS == "49" || supPIS == "99" || supPIS == "" {
					out.avisos["fornecedor_sem_destaque"]++
				}
			}
			ci = append(ci, x)
		}
		if !temCredito(ci) {
			out.avisos["compra_sem_credito"]++
			continue
		}
		d.Itens = ci
		partes.add(part)
		out.entrada.Docs = append(out.entrada.Docs, d)
	}

	if linhasSemCredito > 0 {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "uso_consumo_sem_credito",
			Texto: fmt.Sprintf("%s de uso e consumo sem crédito de PIS/Cofins (Leis 10.637/2002 e 10.833/2003, art. 3º); R$ %s de crédito não foram aproveitados. Arquivos já gerados não são alterados.",
				texto.Plural(linhasSemCredito, "linha", "linhas"), sped.Val(creditoFora)) + semLigacao.notaInteira()})
	}

	if linhasDoAtivo > 0 {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "ativo_f120_f130",
			Texto: fmt.Sprintf("%s do ativo imobilizado sem crédito direto de PIS/Cofins no C170. Se houver direito (Leis 10.637/2002 e 10.833/2003, art. 3º, VI: máquinas e equipamentos para locação, produção ou serviços), escriture no PVA o F120 (pela depreciação) ou o F130 (pelo valor de aquisição), que o sistema não gera.", texto.Plural(linhasDoAtivo, "linha", "linhas"))})
	}
	out.pendentes = append(out.pendentes, semLigacao.pendencias()...)

	// ---- serviços prestados (NFS-e) ----
	rows, err = tx.Query(ctx, `SELECT id, loja_id, numero, status, coalesce(chave, coalesce(codigo_verificacao, coalesce(numero_nfse, ''))), serie, (emissao AT TIME ZONE 'America/Sao_Paulo')::date, competencia, valor_servicos, descontos,
			coalesce(tomador, '{}'::jsonb), coalesce(impostos, '{}'::jsonb), descricao, total_retido FROM notas_servico
		WHERE deleted_at IS NULL AND ambiente = 1 AND status IN ('aprovada', 'cancelada') AND emissao >= $1::date AND emissao < $2::date + 1 ORDER BY loja_id, serie, numero`, ini2, fim2)
	if err != nil {
		return out, err
	}
	type servLinha struct {
		id        uuid.UUID
		loja      uuid.UUID
		numero    int64
		status    string
		chave     string
		serie     int
		emissao   time.Time
		comp      time.Time
		vlr, desc decimal.Decimal
		tomador   []byte
		impostos  []byte
		descr     string
		retido    decimal.Decimal
	}
	var servs []servLinha
	for rows.Next() {
		var x servLinha
		if err := rows.Scan(&x.id, &x.loja, &x.numero, &x.status, &x.chave, &x.serie, &x.emissao, &x.comp, &x.vlr, &x.desc, &x.tomador, &x.impostos, &x.descr, &x.retido); err != nil {
			rows.Close()
			return out, err
		}
		servs = append(servs, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, x := range servs {
		var tom destJSON
		if err := db.DecodificarJSON(x.tomador, &tom, "notas_servico.tomador"); err != nil {
			return out, err
		}
		ref := fmt.Sprintf("%d", x.numero)
		cs := sped.ContribServico{CNPJ: semCNPJ(x.loja, "NFS-e "+ref), Sit: "00", Ser: fmt.Sprint(x.serie), Num: ref, Chave: x.chave, DtDoc: x.emissao, DtExe: x.comp}
		if x.status == "cancelada" {
			cs.Sit = "02"
			out.entrada.Servicos = append(out.entrada.Servicos, cs)
			continue
		}
		if tom.Documento != "" {
			p, cod := deDestinatario(tom)
			p.IE, p.Suframa = "", "" // o tomador do serviço sempre foi gravado sem IE nem Suframa: o arquivo não muda
			cs.CodPart = cod
			partes.add(p)
		}
		base := x.vlr.Sub(x.desc)
		cs.VlDoc, cs.VlDesc, cs.BCPIS, cs.BCCofins = x.vlr, x.desc, base, base
		cs.PIS, cs.Cofins = pct(base, pctPIS), pct(base, pctCofins)
		cs.Item = sped.ContribItem{Num: 1, CodItem: "SERV", Descr: texto.PrimeiroSemAparar(strings.TrimSpace(x.descr), "Prestação de serviços"), VlItem: x.vlr, VlDesc: x.desc,
			CSTPIS: "01", BCPIS: base, AliqPIS: pctPIS, VlPIS: cs.PIS, CSTCofins: "01", BCCofins: base, AliqCof: pctCofins, VlCofins: cs.Cofins}
		var imp struct {
			PIS    struct{ Valor string } `json:"pis"`
			COFINS struct{ Valor string } `json:"cofins"`
		}
		if err := db.DecodificarJSON(x.impostos, &imp, "notas_servico.impostos"); err != nil {
			return out, err
		}
		if num.DecOuZero(imp.PIS.Valor).IsPositive() || num.DecOuZero(imp.COFINS.Valor).IsPositive() {
			out.avisos["servico_retencao"]++
		}
		prods["SERV"] = sped.Produto{Cod: "SERV", Descr: "Prestação de serviços", Unid: "UN", Tipo: "09"}
		out.entrada.Servicos = append(out.entrada.Servicos, cs)
	}

	// ---- bloco F: despesas com direito a crédito (categorias escolhidas) ----
	regras := in.RegrasF100
	if len(regras) == 0 {
		regras, err = lerRegras(ctx, tx)
		if err != nil {
			return out, err
		}
	} else {
		ids := make([]uuid.UUID, 0, len(regras))
		for _, r := range regras {
			ids = append(ids, r.PlanoContaID)
		}
		// DUP-67b: repetidos contam uma vez (duas regras na mesma categoria passam), como antes
		todas, err := db.ExistemTodos(ctx, tx, db.PlanoContas, ids)
		if err != nil {
			return out, err
		}
		if !todas {
			return out, apperr.Invalid(map[string]string{"regras_f100": "Categoria do plano de contas não encontrada."})
		}
	}
	out.regras = regras
	if len(regras) > 0 {
		rows, err = tx.Query(ctx, `SELECT l.numero, l.descricao, l.competencia, l.valor, l.loja_id, l.plano_conta_id, coalesce(p.tipo_pessoa, ''), l.funcionario_id IS NOT NULL FROM lancamentos l
			LEFT JOIN pessoas p ON p.id = l.pessoa_id
			WHERE l.tipo = 'pagar' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.competencia >= $1::date AND l.competencia <= $2::date AND l.plano_conta_id = ANY($3) ORDER BY l.competencia, l.numero`,
			ini2, fim2, planoIDs(regras))
		if err != nil {
			return out, err
		}
		type fLinha struct {
			num   int64
			desc  string
			comp  time.Time
			valor decimal.Decimal
			loja  uuid.UUID
			plano uuid.UUID
			tipo  string
			func_ bool
		}
		var fl []fLinha
		for rows.Next() {
			var x fLinha
			if err := rows.Scan(&x.num, &x.desc, &x.comp, &x.valor, &x.loja, &x.plano, &x.tipo, &x.func_); err != nil {
				rows.Close()
				return out, err
			}
			fl = append(fl, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return out, err
		}
		for _, x := range fl {
			var r ContabRegraF100
			for _, rr := range regras {
				if rr.PlanoContaID == x.plano {
					r = rr
				}
			}
			if x.tipo != "PJ" || x.func_ {
				out.avisos["f100_nao_pj"]++
			}
			out.entrada.F100 = append(out.entrada.F100, sped.ContribF100{CNPJ: semCNPJ(x.loja, fmt.Sprintf("lançamento %d", x.num)), Oper: "0", Dt: x.comp, VlOper: x.valor,
				CSTPIS: "50", BCPIS: x.valor, AliqPIS: pctPIS, VlPIS: pct(x.valor, pctPIS), CSTCofins: "50", BCCofins: x.valor, AliqCof: pctCofins, VlCofins: pct(x.valor, pctCofins),
				Nat: r.NatBCCred, CodCta: texto.PrimeiroSemAparar(r.CodCta, mapa.plano[x.plano].Cod, e.Params.Contas.Despesa), Desc: fmt.Sprintf("%s (lançamento %d)", x.desc, x.num)})
		}
	}

	// ---- saldo de crédito do período anterior (1100/1500) ----
	var resumoAnt []byte
	var compAnt time.Time
	err = tx.QueryRow(ctx, `SELECT resumo, competencia FROM contab_geracoes WHERE tipo = 'sped_contribuicoes' AND competencia < $1::date AND (resumo->>'bloqueantes')::int = 0 AND nome_arquivo <> ''
		ORDER BY competencia DESC, created_at DESC LIMIT 1`, ini2).Scan(&resumoAnt, &compAnt)
	switch {
	case err == nil:
		var r struct {
			PIS    []sped.SaldoCredito `json:"saldos_pis"`
			Cofins []sped.SaldoCredito `json:"saldos_cofins"`
		}
		if err := db.DecodificarJSON(resumoAnt, &r, "contab_geracoes.resumo"); err != nil {
			return out, err
		}
		e.Params.SaldosPIS, e.Params.SaldosCofins = r.PIS, r.Cofins
		if compAnt.Format("2006-01") != mes.AddDate(0, -1, 0).Format("2006-01") {
			out.aviso("saldo_credito_mes", fmt.Sprintf("A última EFD Contribuições gerada aqui é de %s (não é a do mês anterior): o saldo de crédito transportado é o dela. Confira os créditos de %s.", compAnt.Format("01/2006"), mes.AddDate(0, -1, 0).Format("01/2006")))
		}
	case errors.Is(err, pgx.ErrNoRows):
		out.aviso("saldo_credito_anterior", "Não há EFD Contribuições do mês anterior gerada aqui: o saldo de créditos de períodos anteriores foi considerado zero. Se houver, informe-o no PVA (registros 1100 e 1500).")
	default:
		return out, err
	}

	for cod, n := range out.avisos {
		if t, ok := textoAvisoContrib(cod, n); ok {
			out.aviso(cod, t)
		}
	}
	slices.SortFunc(out.pendentes, func(a, b sped.PendenciaSPED) int { return strings.Compare(a.Codigo, b.Codigo) })

	e.Participantes = append(e.Participantes, partes.lista()...)
	for _, p := range prods {
		e.Produtos = append(e.Produtos, p)
	}
	out.entrada = mesclar(out.entrada, e)
	return out, nil
}

// textoAvisoContrib é a mensagem de um aviso contado na coleta, no singular ou no plural; false para código sem mensagem.
func textoAvisoContrib(cod string, n int) (string, bool) {
	var um, varios, resto string // o resto é o trecho que não muda com a contagem
	switch cod {
	case "entrada_propria":
		um, varios = "nota de entrada de emissão própria (não é devolução de venda) não foi incluída: não gera", "notas de entrada de emissão própria (não são devolução de venda) não foram incluídas: não geram"
		resto = " crédito aqui."
	case "devolucao_compra":
		um, varios = "devolução de compra emitida", "devoluções de compra emitidas"
		resto = ": o estorno do crédito (ajuste de redução M110/M510, código 06) não foi lançado; informe no PVA."
	case "devolucao_nao_tributada":
		um, varios = "item de devolução de venda sem tributação ficou", "itens de devolução de venda sem tributação ficaram"
		resto = " sem crédito."
	case "item_sem_receita":
		um, varios = "item de nota de saída sem receita (transferência, remessa, bonificação, devolução de compra) não foi incluído", "itens de nota de saída sem receita (transferência, remessa, bonificação, devolução de compra) não foram incluídos"
		resto = " no arquivo."
	case "nota_sem_receita":
		um, varios = "nota de saída sem receita não foi incluída", "notas de saída sem receita não foram incluídas"
		resto = " no arquivo."
	case "compra_sem_xml":
		um, varios = "nota de compra sem o XML (lançada manualmente) não gera", "notas de compra sem o XML (lançadas manualmente) não geram"
		resto = " crédito: o C170 precisa dos itens."
	case "compra_sem_credito":
		um, varios = "nota de compra sem direito a crédito (fornecedor sem destaque de PIS/Cofins, monofásico, ST, alíquota zero, CFOP de uso e consumo ou ativo) não foi incluída", "notas de compra sem direito a crédito (fornecedor sem destaque de PIS/Cofins, monofásico, ST, alíquota zero, CFOP de uso e consumo ou ativo) não foram incluídas"
		resto = " no arquivo."
	case "fornecedor_sem_destaque":
		um, varios = "item de compra com CST 49/99 ou sem PIS/Cofins no XML de fornecedor que não é do Simples Nacional não gerou", "itens de compra com CST 49/99 ou sem PIS/Cofins no XML de fornecedor que não é do Simples Nacional não geraram"
		resto = " crédito (sem destaque de PIS/Cofins)."
	case "credito_simples":
		um, varios = "item de compra de fornecedor do Simples Nacional gerou", "itens de compra de fornecedor do Simples Nacional geraram"
		resto = " crédito de PIS/Cofins (1,65% e 7,6%) sobre o custo de aquisição, como a Solução de Consulta COSIT/8ª RF nº 8005/2020 e o art. 3º das Leis 10.637/2002 e 10.833/2003 permitem; o fornecedor não destaca PIS/Cofins, o crédito não depende disso."
	case "compra_monofasica":
		um, varios = "item de compra", "itens de compra"
		resto = " sem crédito por incidência monofásica (NCM da lista parcial das Leis 10.147/2000, 10.485/2002, 9.718/1998 e 13.097/2015, ou fornecedor com alíquota acima da básica): CST 70. Lista versão " + sped.TabelaMonofasicaVersao + ": produto monofásico fora dela com CST 01 e alíquota básica gera crédito indevido, confira."
	case "f100_nao_pj":
		um, varios = "lançamento do bloco F", "lançamentos do bloco F"
		resto = " sem fornecedor pessoa jurídica (sem cadastro, pessoa física ou funcionário): só despesa paga a pessoa jurídica dá crédito (Leis 10.637, art. 3º, e 10.833, art. 3º). Confira antes de transmitir."
	case "servico_retencao":
		um, varios = "NFS-e", "NFS-e"
		resto = " com PIS/Cofins retido pelo tomador: a retenção (F600, M200 campo 06) não foi lançada; informe no PVA."
	default:
		return "", false
	}
	return texto.Plural(n, um, varios) + resto, true
}

// mesclar junta o que a coleta preencheu (documentos, serviços, F100) com a base montada antes (matriz, contador, parâmetros).
func mesclar(a, b sped.EntradaContrib) sped.EntradaContrib {
	b.Docs, b.Servicos, b.F100 = a.Docs, a.Servicos, a.F100
	return b
}

func planoIDs(r []ContabRegraF100) []uuid.UUID {
	var ids []uuid.UUID
	for _, x := range r {
		ids = append(ids, x.PlanoContaID)
	}
	return ids
}

func temCredito(ci []sped.ContribItem) bool {
	for _, it := range ci {
		if it.CSTPIS >= "50" && it.CSTPIS <= "66" {
			return true
		}
	}
	return false
}

func paraContrib(it sped.ItemDoc) sped.ContribItem {
	return sped.ContribItem{Num: it.Num, CodItem: it.CodItem, Descr: it.Descr, Unid: it.Unid, Qtd: it.Qtd, VlItem: it.VlItem, VlDesc: it.VlDesc,
		CSTICMS: it.CST, CFOP: it.CFOP, BCICMS: it.BC, AliqICMS: it.Aliq, VlICMS: it.Vl,
		CSTPIS: it.CSTPIS, BCPIS: it.BCPIS, AliqPIS: it.AliqPIS, VlPIS: it.VlPIS,
		CSTCofins: it.CSTCofins, BCCofins: it.BCCofins, AliqCof: it.AliqCofins, VlCofins: it.VlCofins}
}

// semCreditoPISCofins deixa a linha de compra com o CST 70 (aquisição sem direito a crédito), sem base nem valor.
func semCreditoPISCofins(x *sped.ContribItem) {
	x.CSTPIS, x.CSTCofins = "70", "70"
	x.BCPIS, x.BCCofins, x.AliqPIS, x.AliqCof, x.VlPIS, x.VlCofins = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
}
