package jadlog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
)

// Modalidade é um serviço da Jadlog que a empresa quer cotar: o código da modalidade negociada no contrato e o nome para a tela.
type Modalidade struct {
	Codigo string
	Nome   string
}

// ModalidadesConhecidas são as de uso comum (código da «Tabela 2» do documento; o texto extraído do PDF não traz a tabela, então os
// códigos vêm da prática dos integradores) (confirmar com o contrato). A empresa escolhe quais cotar; só as negociadas respondem.
var ModalidadesConhecidas = []Modalidade{{"3", ".Package"}, {"0", "Expresso"}, {"4", "Rodoviário"}, {"5", "Econômico"}, {"9", ".Com"}}

// ModalidadesPadrao é o que se cota sem configuração.
var ModalidadesPadrao = ModalidadesConhecidas[:2]

const maxModalidades = 10

var reCodigo = regexp.MustCompile(`^\d{1,2}$`)

var listaModalidades = frete.ListaConfig{
	Chave: "modalidades", Codigo: reCodigo, Max: maxModalidades, Plural: "modalidades",
	Padrao:       []frete.ItemConfig{{Codigo: "3", Nome: ".Package"}, {Codigo: "0", Nome: "Expresso"}},
	MsgVazio:     "escolha ao menos uma modalidade da Jadlog",
	MsgCodigo:    "o código da modalidade tem 1 ou 2 números (ex.: 3)",
	NomeFallback: nomeDaModalidade,
}

// nomeDaModalidade: o nome dos conhecidos vale mesmo fora dos padrões.
func nomeDaModalidade(cod string) string {
	for _, m := range ModalidadesConhecidas {
		if m.Codigo == cod {
			return m.Nome
		}
	}
	return "Modalidade " + cod
}

// ModalidadesDe lê as modalidades da configuração da conexão (config.modalidades); sem nenhuma, as padrão.
func ModalidadesDe(cfg map[string]any) []Modalidade {
	var out []Modalidade
	for _, i := range listaModalidades.Ler(cfg) {
		out = append(out, Modalidade{Codigo: i.Codigo, Nome: i.Nome})
	}
	return out
}

// ValidarConfig confere e normaliza a configuração da conexão: {"modalidades":[{"codigo","nome"}]}.
func (c *Conector) ValidarConfig(in map[string]any) (map[string]any, error) {
	return listaModalidades.Validar(in)
}

const (
	// A Jadlog pede o maior peso entre o real e o cubado (documento 2.3). Fator de cubagem: 6.000 cm³ por kg (confirmar com o contrato).
	fatorCubagem  = 6000.0
	porChamada    = 3 // o grupo «frete» aceita de 1 a 3 itens
	transportador = "Jadlog"
)

// pesoEValor soma o pedido todo numa remessa só (o simulador cota o peso total): maior entre peso real e cubado de cada unidade, e o
// valor declarado.
func pesoEValor(vols []frete.Volume) (kg float64, declarado float64, err error) {
	var total, seguro decimal.Decimal
	for _, v := range vols {
		q := v.Quantidade
		if q < 1 {
			q = 1
		}
		cubado := v.ComprimentoCm.Mul(v.LarguraCm).Mul(v.AlturaCm).Div(decimal.NewFromFloat(fatorCubagem))
		un := v.PesoKg
		if cubado.GreaterThan(un) {
			un = cubado
		}
		total = total.Add(un.Mul(decimal.NewFromInt(int64(q))))
		seguro = seguro.Add(v.Seguro.Mul(decimal.NewFromInt(int64(q))))
	}
	if !total.IsPositive() {
		return 0, 0, fmt.Errorf("%w: sem peso", frete.ErrDados)
	}
	kg, _ = total.Round(3).Float64()
	declarado, _ = seguro.Round(2).Float64()
	return math.Max(kg, 0.001), declarado, nil
}

// Cotar devolve preço e prazo de cada modalidade configurada. Uma modalidade que o contrato ou o trecho não atende volta com Erro,
// sem derrubar as outras; recusa da chamada inteira (token, contrato) volta como erro.
func (c *Conector) Cotar(ctx context.Context, cred integracoes.Credenciais, mods []Modalidade, p frete.Pedido) ([]frete.Opcao, error) {
	if err := faltaCampo(cred); err != nil {
		return nil, fmt.Errorf("%w: %s", frete.ErrCredencial, err.Error())
	}
	if len(p.Volumes) == 0 {
		return nil, fmt.Errorf("%w: sem volumes", frete.ErrDados)
	}
	kg, declarado, err := pesoEValor(p.Volumes)
	if err != nil {
		return nil, err
	}
	byCod := map[string]itemFrete{}
	falhou := map[string]string{} // modalidades de um grupo que a Jadlog recusou: o resto da cotação segue
	var ultimoErro error
	ok := 0
	for i := 0; i < len(mods); i += porChamada {
		fim := min(i+porChamada, len(mods))
		var itens []itemFrete
		for _, m := range mods[i:fim] {
			n, _ := strconv.Atoi(m.Codigo)
			itens = append(itens, itemFrete{CEPOri: p.CEPOrigem, CEPDes: p.CEPDestino, Peso: kg, Modalidade: n, VlDeclar: declarado})
		}
		rs, err := c.chamar(ctx, cred, itens)
		if err != nil {
			var e *ErroAPI
			if ctx.Err() != nil || (errors.As(err, &e) && e.Credencial()) {
				return nil, err // o prazo acabou ou o acesso foi recusado: vale para todos os grupos
			}
			ultimoErro = err
			for _, m := range mods[i:fim] {
				falhou[m.Codigo] = limpa(err.Error())
			}
			continue
		}
		ok++
		for j, r := range rs {
			cod := strconv.Itoa(r.Modalidade)
			if j < len(itens) && r.Modalidade == 0 && itens[j].Modalidade != 0 { // resposta sem a modalidade: vale a ordem
				cod = strconv.Itoa(itens[j].Modalidade)
			}
			byCod[cod] = r
		}
	}
	if ok == 0 && ultimoErro != nil {
		return nil, ultimoErro // todos os grupos falharam
	}
	out := make([]frete.Opcao, 0, len(mods))
	for _, m := range mods {
		o := frete.Opcao{ServicoID: m.Codigo, Servico: m.Nome, Transportadora: transportador}
		r, achou := byCod[m.Codigo]
		switch {
		case falhou[m.Codigo] != "":
			o.Erro = falhou[m.Codigo]
		case achou && r.Erro != nil:
			o.Erro = erroDeItem(r.Erro)
		case !achou || r.VlTotal == nil || *r.VlTotal <= 0:
			o.Erro = "Modalidade sem preço para este trecho."
		default:
			o.Preco = decimal.NewFromFloat(*r.VlTotal).Round(2)
			o.PrazoMin, o.PrazoMax = r.Prazo, r.Prazo
		}
		out = append(out, o)
	}
	return out, nil
}

func erroDeItem(e *grupoErro) string {
	if m := limpa(e.Descricao); m != "" {
		return m
	}
	return "Modalidade indisponível para este trecho."
}
