package frete

import (
	"context"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/db"
)

// FRT-02: frete próprio da loja (entrega local). Mais um Cotador da cotação, ao lado das transportadoras: nenhuma chamada externa, o
// preço sai das regras da empresa (tabela frete_regras). Vale a regra mais específica; sem regra que sirva, não há opção (não inventa preço).

// ProvedorPropria é o id do cotador próprio nas opções da cotação (não é um cartão da Central: não há conexão).
const ProvedorPropria = "propria"

// Local é o Cotador sem conexão na Central (cálculo local): o service o consulta sempre, sem credencial. Sem regra que sirva ao
// destino ele devolve zero opções e não conta como provedor que respondeu; o fluxo da venda fica o de sempre (regra 11).
type Local interface {
	Cotador
	SemConexao()
}

// Propria cota pelas regras de frete da empresa.
type Propria struct{ DB *db.DB }

var _ Local = Propria{}

func (Propria) Provedor() string { return ProvedorPropria }
func (Propria) Nome() string     { return "Entrega própria" }
func (Propria) Artigo() string   { return "a" }

func (Propria) SemConexao() {}

// Cotar acha a regra mais específica para o destino, o peso e a loja do pedido e devolve uma só opção (ou nenhuma).
func (p Propria) Cotar(ctx context.Context, _ Conta, ped Pedido) ([]Opcao, error) {
	var regras []regra
	err := p.DB.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		regras, err = lerRegras(ctx, tx, true, ped.LojaID)
		return err
	})
	if err != nil {
		return nil, err
	}
	r, ok := EscolherRegra(regras, ped)
	if !ok {
		return nil, nil
	}
	return []Opcao{{ServicoID: r.ID.String(), Servico: r.Nome, Transportadora: "Entrega própria", Preco: r.PrecoPara(ped.ValorPedido), PrazoMin: r.PrazoDias, PrazoMax: r.PrazoDias}}, nil
}

// regra é a linha de frete_regras já lida.
type regra struct {
	ID          uuid.UUID
	LojaID      *uuid.UUID
	Nome        string
	Tipo        string
	CEPDe       string
	CEPAte      string
	CidadeIBGE  string
	Bairro      string
	PesoAte     *decimal.Decimal
	Valor       decimal.Decimal
	GratisAcima *decimal.Decimal
	PrazoDias   int
	Ordem       int
}

// PrecoPara: o valor da regra, ou zero quando o pedido chega ao «grátis acima de».
func (r regra) PrecoPara(valorPedido decimal.Decimal) decimal.Decimal {
	if r.GratisAcima != nil && valorPedido.Cmp(*r.GratisAcima) >= 0 {
		return decimal.Zero
	}
	return r.Valor
}

const tierBairro, tierCEP, tierCidade = 0, 1, 2

func (r regra) tier() int {
	switch r.Tipo {
	case "bairro":
		return tierBairro
	case "cep":
		return tierCEP
	}
	return tierCidade
}

// largura é o tamanho da faixa de CEP (as outras regras não têm).
func (r regra) largura() int {
	a, _ := strconv.Atoi(r.CEPDe)
	b, _ := strconv.Atoi(r.CEPAte)
	return b - a
}

// serve diz se a regra atende o destino, o peso e a loja do pedido.
func (r regra) serve(p Pedido, peso decimal.Decimal) bool {
	if r.LojaID != nil && *r.LojaID != p.LojaID {
		return false
	}
	if r.PesoAte != nil && peso.Cmp(*r.PesoAte) > 0 {
		return false
	}
	switch r.Tipo {
	case "cep":
		return p.CEPDestino >= r.CEPDe && p.CEPDestino <= r.CEPAte
	case "cidade":
		return p.CidadeIBGE != "" && p.CidadeIBGE == r.CidadeIBGE
	case "bairro":
		return p.CidadeIBGE != "" && p.CidadeIBGE == r.CidadeIBGE && p.Bairro != "" && ibge.Normalizar(p.Bairro) == ibge.Normalizar(r.Bairro)
	}
	return false
}

// EscolherRegra devolve a regra mais específica que serve: bairro, depois faixa de CEP (a menor), depois cidade; no mesmo grau, a da
// loja antes da de todas as lojas, a de menor limite de peso, e por fim a de menor ordem. Peso fora de toda faixa = nenhuma regra.
func EscolherRegra(regras []regra, p Pedido) (regra, bool) {
	var peso decimal.Decimal
	for _, v := range p.Volumes {
		peso = peso.Add(v.PesoKg.Mul(decimal.NewFromInt(int64(max(v.Quantidade, 1)))))
	}
	var ok []regra
	for _, r := range regras {
		if r.serve(p, peso) {
			ok = append(ok, r)
		}
	}
	if len(ok) == 0 {
		return regra{}, false
	}
	sort.SliceStable(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if a.tier() != b.tier() {
			return a.tier() < b.tier()
		}
		if a.largura() != b.largura() {
			return a.largura() < b.largura()
		}
		if (a.LojaID != nil) != (b.LojaID != nil) {
			return a.LojaID != nil
		}
		if (a.PesoAte != nil) != (b.PesoAte != nil) {
			return a.PesoAte != nil
		}
		if a.PesoAte != nil && a.PesoAte.Cmp(*b.PesoAte) != 0 {
			return a.PesoAte.Cmp(*b.PesoAte) < 0
		}
		return a.Ordem < b.Ordem
	})
	return ok[0], true
}

const regraCols = `id, loja_id, nome, tipo, coalesce(cep_de, ''), coalesce(cep_ate, ''), coalesce(cidade_ibge, ''), coalesce(bairro, ''), peso_ate::text, valor::text, gratis_acima::text, prazo_dias, ordem`

func lerRegras(ctx context.Context, tx pgx.Tx, soAtivas bool, loja uuid.UUID) ([]regra, error) {
	rows, err := tx.Query(ctx, `SELECT `+regraCols+` FROM frete_regras WHERE (NOT $1 OR ativo) AND (loja_id IS NULL OR loja_id = $2) ORDER BY ordem, nome`, soAtivas, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []regra
	for rows.Next() {
		var r regra
		var peso, valor, gratis *string
		if err := rows.Scan(&r.ID, &r.LojaID, &r.Nome, &r.Tipo, &r.CEPDe, &r.CEPAte, &r.CidadeIBGE, &r.Bairro, &peso, &valor, &gratis, &r.PrazoDias, &r.Ordem); err != nil {
			return nil, err
		}
		r.Valor = decimal.RequireFromString(*valor)
		if peso != nil {
			d := decimal.RequireFromString(*peso)
			r.PesoAte = &d
		}
		if gratis != nil {
			d := decimal.RequireFromString(*gratis)
			r.GratisAcima = &d
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
