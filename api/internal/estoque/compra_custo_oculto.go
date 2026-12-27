package estoque

// custo-58: quem tem o campo «custo» oculto (PERM-17) não recebe nenhum valor da compra — unitário, desconto, subtotal, frete,
// impostos, totais nem parcelas —, porque qualquer um deles devolve o custo pela conta. As etiquetas «sensivel» cuidam da leitura;
// aqui fica a gravação: o que a tela não recebeu volta em branco e não pode virar zero.

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// custosDoCadastro é o custo que a tela põe numa linha nova (itens.ObterParaOperacao): o custo do produto e o custo final do serviço,
// por unidade de estoque.
func custosDoCadastro(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := tx.Query(ctx, `SELECT id, CASE WHEN tipo = 'produto' THEN custo ELSE custo + despesas_acessorias + outras_despesas END
		FROM itens WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]decimal.Decimal{}
	var id uuid.UUID
	var custo decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&id, &custo}, func() error {
		out[id] = custo
		return nil
	})
	return out, err
}

// vemDaNota diz se a compra nova saiu de um XML: traz o comprovante da leitura, ou uma linha da nota sem custo.
func vemDaNota(in CompraInput) bool {
	return in.ComprovanteXML != "" || slices.ContainsFunc(in.Itens, func(it CompraItemInput) bool { return it.NItemXML != nil && strings.TrimSpace(it.CustoUnit) == "" })
}

var errSemValoresDaNota = apperr.InvalidMsg("Não foi possível usar os valores do XML nesta compra. Escolha o fornecedor com o mesmo CPF ou CNPJ do emitente da nota e leia o XML novamente, nesta loja, ou solicite a quem tem acesso ao custo para salvar.")

// completarDaNota preenche, com o XML autenticado da leitura, o que a tela de quem não vê o custo não recebeu: o custo de cada
// linha (pelo nItem), o frete e o valor das parcelas. Sem os valores da nota a gravação é recusada: entrar com o custo do cadastro e
// frete zero gravaria dinheiro errado sem ninguém ver.
func (s *Service) completarDaNota(ctx context.Context, in CompraInput) (CompraInput, error) {
	p := authctx.Atual(ctx)
	var documento string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT coalesce(documento, '') FROM pessoas WHERE id = $1`, in.FornecedorID).Scan(&documento)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	})
	if err != nil {
		return in, err
	}
	_, origem := s.abrirComprovanteXML(in.ComprovanteXML, contextoComprovanteXML(p.TenantID, p.LojaID, in.NFeChave, documento))
	if origem == "" {
		return in, errSemValoresDaNota
	}
	nota, err := s.lerXMLSemPermissao(ctx, []byte(origem))
	if err != nil {
		return in, err
	}
	custos := map[int]string{}
	for _, it := range nota.Itens {
		custos[it.NItemXML] = it.CustoUnit
	}
	in.Itens = slices.Clone(in.Itens)
	for i, it := range in.Itens {
		if strings.TrimSpace(it.CustoUnit) == "" && it.NItemXML != nil {
			custo, ok := custos[*it.NItemXML]
			if !ok {
				return in, errSemValoresDaNota
			}
			in.Itens[i].CustoUnit = custo
		}
	}
	if strings.TrimSpace(in.Frete) == "" {
		in.Frete = nota.Frete
	}
	if len(in.Parcelas) == len(nota.Parcelas) && len(in.Parcelas) > 0 {
		if slices.ContainsFunc(in.Parcelas, parcelaComValor) { // os da nota entrariam por cima do que foi digitado
			return in, errValorOculto
		}
		in.Parcelas = slices.Clone(in.Parcelas)
		for i := range in.Parcelas {
			in.Parcelas[i].Valor = nota.Parcelas[i].Valor
		}
		in.parcelasDaNota = true
	}
	return in, nil
}

// errValorOculto: o que quem não vê o custo preencher num valor já gravado (ou vindo da nota) seria trocado sem aviso. Recusa mesmo que
// seja igual ao gravado: comparar responderia qual é o valor.
var errValorOculto = apperr.InvalidMsg("O seu acesso não permite ver o custo: deixe em branco os valores (frete, impostos, desconto, custos e parcelas). O que já está gravado é mantido.")

func parcelaComValor(p ParcelaInput) bool { return strings.TrimSpace(p.Valor) != "" }

// recusarDescarte confere, numa alteração, o que preservarCustoCompra, manterCabecalho e repartirParcelas jogariam fora. A linha nova
// fica de fora: o custo digitado nela é o que se grava.
func recusarDescarte(in CompraInput, gravada Compra) error {
	preenchido := func(v ...string) bool {
		return slices.ContainsFunc(v, func(s string) bool { return strings.TrimSpace(s) != "" })
	}
	if preenchido(in.Frete, in.Impostos, in.Desconto) || slices.ContainsFunc(in.Parcelas, parcelaComValor) ||
		in.DescontoTipo != "" && in.DescontoTipo != gravada.DescontoTipo ||
		in.FreteSoma != nil && *in.FreteSoma != gravada.FreteSoma || in.ImpostosSoma && !gravada.ImpostosSoma {
		return errValorOculto
	}
	par, _, err := casarLinhasCompra(in.Itens, gravada.Itens, false, nil)
	if err != nil {
		return err
	}
	for i, j := range par {
		if j >= 0 && preenchido(in.Itens[i].CustoUnit, in.Itens[i].Desconto) {
			return errValorOculto
		}
	}
	return nil
}

// ConferirDescarte recusa o pedido de um agente sem o custo antes de ele existir: aprovado, gravaria menos do que mostrou.
func (s *Service) ConferirDescarte(ctx context.Context, id uuid.UUID, in CompraInput) error {
	if !acesso.CustoOculto(ctx) {
		return nil
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		gravada, err := obterCompra(ctx, tx, id, false)
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return nil // a ferramenta responde o erro de sempre
		}
		if err != nil {
			return err
		}
		return recusarDescarte(in, gravada)
	})
}

// manterCabecalho devolve à entrada os valores gravados do cabeçalho, que quem não vê o custo recebeu em branco.
func manterCabecalho(in *CompraInput, gravada Compra) {
	in.Frete, in.Impostos, in.Desconto, in.DescontoTipo = gravada.Frete, gravada.Impostos, gravada.Desconto, gravada.DescontoTipo
	in.FreteSoma, in.ImpostosSoma = &gravada.FreteSoma, gravada.ImpostosSoma
}

// repartirParcelas dá valor às parcelas de quem não os vê: na compra gravada, os valores de antes na proporção do total novo (os
// mesmos, se o total não mudou); na nota importada, os da nota; sem nada disso, partes iguais. Os centavos que sobram vão na última.
// Numa compra nova, o valor que a pessoa digitou vale.
func repartirParcelas(in *CompraInput, antes *Compra, total decimal.Decimal) {
	n := len(in.Parcelas)
	if n == 0 {
		return
	}
	var pesos []string
	switch {
	case antes != nil:
		if len(antes.Parcelas) == n {
			for _, p := range antes.Parcelas {
				pesos = append(pesos, p.Valor)
			}
		}
	case in.parcelasDaNota:
		for _, p := range in.Parcelas {
			pesos = append(pesos, p.Valor)
		}
	case slices.ContainsFunc(in.Parcelas, func(p ParcelaInput) bool { return strings.TrimSpace(p.Valor) != "" }):
		return
	}
	soma := decimal.Zero
	for _, v := range pesos {
		soma = soma.Add(num.DecOuZero(v))
	}
	in.Parcelas = slices.Clone(in.Parcelas)
	resto := total
	for i := range in.Parcelas {
		v := resto
		if i < n-1 {
			if soma.IsPositive() {
				v = total.Mul(num.DecOuZero(pesos[i])).Div(soma).Round(2)
			} else {
				v = total.Div(decimal.NewFromInt(int64(n))).Truncate(2)
			}
		}
		resto = resto.Sub(v)
		in.Parcelas[i].Valor = v.StringFixed(2)
	}
}

// somaDiferente é a recusa das parcelas; quem não vê o custo não recebe as quantias.
func somaDiferente(ctx context.Context, soma, total decimal.Decimal) string {
	if acesso.OcultaQuantias(ctx) {
		return "A soma das parcelas é diferente do total da compra."
	}
	return "A soma das parcelas (" + br.Reais(soma) + ") é diferente do total (" + br.Reais(total) + ")."
}
