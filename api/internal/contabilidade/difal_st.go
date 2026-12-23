package contabilidade

// SPED-55: o que a EFD ICMS/IPI precisa para o E200 (ST) e o E300 (DIFAL e FCP do destino) e que não sai das notas: guias,
// inscrições de substituto, saldos anteriores e ajustes. Só vale com a chave fiscal_lojas.efd_difal_st ligada na loja.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// ContabParamsUF são os dados de uma UF na apuração da ST e do DIFAL.
type ContabParamsUF struct {
	UF              string `json:"uf" minLength:"2" maxLength:"2" jsonschema:"sigla da UF"`
	IEST            string `json:"ie_st,omitempty" required:"false" doc:"Inscrição estadual de substituto tributário nesta UF (registro 0015); vazio = a do SPED anterior" jsonschema:"inscrição estadual de substituto nesta UF (registro 0015); vazio = a do SPED anterior gerado aqui"`
	STCodReceita    string `json:"st_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do ICMS-ST (E250)" jsonschema:"COD_REC da guia do ICMS-ST (E250)"`
	STVencimento    string `json:"st_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do ICMS-ST" jsonschema:"vencimento AAAA-MM-DD da guia do ICMS-ST"`
	DIFALCodReceita string `json:"difal_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do DIFAL (E316)" jsonschema:"COD_REC da guia do DIFAL (E316)"`
	DIFALVencimento string `json:"difal_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do DIFAL" jsonschema:"vencimento AAAA-MM-DD da guia do DIFAL"`
	FCPCodReceita   string `json:"fcp_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do FCP do destino (E316)" jsonschema:"COD_REC da guia do FCP do destino (E316)"`
	FCPVencimento   string `json:"fcp_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do FCP do destino" jsonschema:"vencimento AAAA-MM-DD da guia do FCP do destino"`
	SaldoST         string `json:"saldo_credor_st,omitempty" required:"false" doc:"Saldo credor anterior da ST; vazio = o do SPED anterior" jsonschema:"saldo credor anterior da ST; vazio = o do SPED anterior gerado aqui"`
	SaldoDIFAL      string `json:"saldo_credor_difal,omitempty" required:"false" doc:"Saldo credor anterior do DIFAL; vazio = o do SPED anterior" jsonschema:"saldo credor anterior do DIFAL; vazio = o do SPED anterior gerado aqui"`
	SaldoFCP        string `json:"saldo_credor_fcp,omitempty" required:"false" doc:"Saldo credor anterior do FCP; vazio = o do SPED anterior" jsonschema:"saldo credor anterior do FCP do destino; vazio = o do SPED anterior gerado aqui"`
}

// ContabAjusteDoc liga um ajuste a uma nota do mês (E240 ou E313).
type ContabAjusteDoc struct {
	Chave   string `json:"chave" minLength:"44" maxLength:"44" jsonschema:"chave de acesso da nota do mês"`
	CodItem string `json:"codigo_item,omitempty" required:"false" maxLength:"60" jsonschema:"código do item da nota, se o ajuste for de um item"`
	Valor   string `json:"valor" jsonschema:"valor do ajuste nesta nota, ex.: 10.00"`
}

// ContabAjusteUF é um ajuste da apuração (E220 ou E311). UF, imposto e tipo saem do código da Tabela 5.1.1.
type ContabAjusteUF struct {
	Codigo     string            `json:"codigo" minLength:"8" maxLength:"8" doc:"COD_AJ_APUR: UF, 1 (ST), 2 (DIFAL) ou 3 (FCP), tipo de 0 a 5 e 4 dígitos" jsonschema:"código da Tabela 5.1.1: UF, 1 (ST), 2 (DIFAL) ou 3 (FCP), tipo (0/1 outros débitos, 2/3 outros créditos, 4 deduções, 5 débito especial) e 4 dígitos; ex.: SP129999"`
	Descricao  string            `json:"descricao,omitempty" required:"false" maxLength:"255" jsonschema:"descrição; obrigatória nos códigos genéricos (final 9999)"`
	Valor      string            `json:"valor" jsonschema:"valor do ajuste, ex.: 10.00"`
	Documentos []ContabAjusteDoc `json:"documentos,omitempty" required:"false" maxItems:"200" jsonschema:"notas do mês ligadas ao ajuste (opcional)"`
}

// resumoUF é o que a geração guarda de cada UF: o saldo credor do mês seguinte e a inscrição de substituto saem daqui.
type resumoUF struct {
	UF            string `json:"uf"`
	IEST          string `json:"iest,omitempty"`
	STRecolher    string `json:"st_recolher"`
	STSaldo       string `json:"st_saldo"`
	DIFALRecolher string `json:"difal_recolher"`
	DIFALSaldo    string `json:"difal_saldo"`
	FCPRecolher   string `json:"fcp_recolher"`
	FCPSaldo      string `json:"fcp_saldo"`
}

func resumoDasUFs(ufs []sped.ApuracaoUF) []resumoUF {
	out := make([]resumoUF, len(ufs))
	for i, u := range ufs {
		out[i] = resumoUF{UF: u.UF, IEST: u.IEST,
			STRecolher: u.ST.TotalRecolhimento.StringFixed(2), STSaldo: u.ST.CredorTransportar.StringFixed(2),
			DIFALRecolher: u.DIFAL.TotalRecolhimento.StringFixed(2), DIFALSaldo: u.DIFAL.CredorTransportar.StringFixed(2),
			FCPRecolher: u.FCP.TotalRecolhimento.StringFixed(2), FCPSaldo: u.FCP.CredorTransportar.StringFixed(2)}
	}
	return out
}

const msgApuracaoDesligada = "A apuração do DIFAL e da ST na EFD está desligada nesta loja (um administrador liga em Fiscal › Configurações)."

// recusarDifalSTDesligado: com a chave desligada, o arquivo é o de sempre e não aceita dados que ele ignoraria.
func recusarDifalSTDesligado(in ContabParamsSPED) error {
	switch {
	case len(in.UFs) > 0:
		return apperr.Invalid(map[string]string{"ufs": msgApuracaoDesligada})
	case len(in.Ajustes) > 0:
		return apperr.Invalid(map[string]string{"ajustes": msgApuracaoDesligada})
	}
	return nil
}

// apuracaoDifalST monta a entrada do E200 e do E300: o que o SPED anterior deixou (saldo credor e inscrição de substituto), o que
// veio no pedido por cima e os ajustes ligados às notas do mês.
func apuracaoDifalST(ctx context.Context, tx pgx.Tx, mes time.Time, in ContabParamsSPED, estabUF string, docs []sped.Documento) (*sped.DifalST, error) {
	ufs := map[string]*sped.ParamsUF{}
	de := func(uf string) *sped.ParamsUF {
		p := ufs[uf]
		if p == nil {
			p = &sped.ParamsUF{UF: uf}
			ufs[uf] = p
		}
		return p
	}
	anteriores, err := ufsDoMesAnterior(ctx, tx, mes, in.LojaID)
	if err != nil {
		return nil, err
	}
	for _, a := range anteriores {
		p := de(a.UF)
		p.IEST, p.SaldoST, p.SaldoDIFAL, p.SaldoFCP = a.IEST, num.DecOuZero(a.STSaldo), num.DecOuZero(a.DIFALSaldo), num.DecOuZero(a.FCPSaldo)
	}
	vistas := map[string]bool{}
	for _, x := range in.UFs {
		uf := strings.ToUpper(strings.TrimSpace(x.UF))
		if !br.UFValida(uf) || vistas[uf] {
			return nil, apperr.Invalid(map[string]string{"ufs": "Informe cada UF uma vez, pela sigla."})
		}
		vistas[uf] = true
		p := de(uf)
		if ie := br.Digits(x.IEST); ie != "" {
			if len(ie) < 2 || len(ie) > 14 {
				return nil, apperr.Invalid(map[string]string{"ufs": "A inscrição estadual de substituto de " + uf + " deve ter de 2 a 14 dígitos."})
			}
			p.IEST = ie
		}
		for _, g := range []struct {
			cod, venc, nome string
			destino         *sped.Guia
		}{{x.STCodReceita, x.STVencimento, "ICMS-ST", &p.ST}, {x.DIFALCodReceita, x.DIFALVencimento, "DIFAL", &p.DIFAL}, {x.FCPCodReceita, x.FCPVencimento, "FCP", &p.FCP}} {
			g.destino.CodReceita = strings.TrimSpace(g.cod)
			if v := strings.TrimSpace(g.venc); v != "" {
				t, ok := br.DataISO(v)
				if !ok {
					return nil, apperr.Invalid(map[string]string{"ufs": "Vencimento do " + g.nome + " de " + uf + ": " + br.MsgDataCurta})
				}
				g.destino.Vencimento = t
			}
		}
		for _, s := range []struct {
			texto   string
			destino *decimal.Decimal
		}{{x.SaldoST, &p.SaldoST}, {x.SaldoDIFAL, &p.SaldoDIFAL}, {x.SaldoFCP, &p.SaldoFCP}} {
			if strings.TrimSpace(s.texto) == "" {
				continue
			}
			v, ok := num.Texto(s.texto)
			if !ok || v.IsNegative() {
				return nil, apperr.Invalid(map[string]string{"ufs": "O saldo credor anterior de " + uf + " deve ser um valor não negativo."})
			}
			*s.destino = v.Round(2)
		}
	}
	out := &sped.DifalST{}
	for _, p := range ufs {
		out.UFs = append(out.UFs, *p)
	}
	slices.SortFunc(out.UFs, func(a, b sped.ParamsUF) int { return strings.Compare(a.UF, b.UF) })
	out.Ajustes, err = ajustesDaApuracao(in.Ajustes, estabUF, docs)
	return out, err
}

func ajustesDaApuracao(in []ContabAjusteUF, estabUF string, docs []sped.Documento) ([]sped.AjusteUF, error) {
	erro := func(msg string) ([]sped.AjusteUF, error) {
		return nil, apperr.Invalid(map[string]string{"ajustes": msg})
	}
	porChave := map[string]sped.Documento{}
	for _, d := range docs {
		if d.Sit == "00" && d.Chave != "" {
			porChave[d.Chave] = d
		}
	}
	var out []sped.AjusteUF
	for _, x := range in {
		cod := strings.ToUpper(strings.TrimSpace(x.Codigo))
		uf, imposto, _, ok := sped.LerCodigoAjuste(cod)
		if !ok {
			return erro("Código de ajuste inválido (" + cod + "): UF, 1 (ST), 2 (DIFAL) ou 3 (FCP), tipo de 0 a 5 e 4 dígitos.")
		}
		if imposto != sped.AjusteST && uf == estabUF {
			return erro("O E300 não se apresenta para a UF do próprio estabelecimento: " + cod + ".")
		}
		v, ok := num.Texto(x.Valor)
		if !ok || !v.Round(2).IsPositive() {
			return erro("O valor do ajuste " + cod + " deve ser maior que zero.")
		}
		a := sped.AjusteUF{Codigo: cod, Descricao: strings.TrimSpace(x.Descricao), Valor: v.Round(2)}
		if a.Descricao == "" && strings.HasSuffix(cod, "9999") {
			return erro("O código genérico " + cod + " pede a descrição do ajuste.")
		}
		for _, x := range x.Documentos {
			d, ok := porChave[x.Chave]
			if !ok {
				return erro("A nota " + x.Chave + " do ajuste " + cod + " não está entre as notas regulares do mês desta loja.")
			}
			if imposto == sped.AjusteST && d.CodPart == "" {
				return erro("A nota " + d.Num + "/" + d.Ser + " não tem participante: o E240 exige um.")
			}
			if x.CodItem != "" && !slices.ContainsFunc(d.Itens, func(it sped.ItemDoc) bool { return it.CodItem == x.CodItem }) {
				return erro("A nota " + d.Num + "/" + d.Ser + " não tem o item " + x.CodItem + ".")
			}
			vd, ok := num.Texto(x.Valor)
			if !ok || !vd.Round(2).IsPositive() {
				return erro("O valor por nota do ajuste " + cod + " deve ser maior que zero.")
			}
			a.Docs = append(a.Docs, sped.AjusteDoc{CodPart: d.CodPart, Mod: d.Mod, Ser: d.Ser, Num: d.Num, Chave: d.Chave, CodItem: x.CodItem, DtDoc: d.DtDoc, Valor: vd.Round(2)})
		}
		out = append(out, a)
	}
	return out, nil
}

// ufsDoMesAnterior lê o que o último SPED gerado do mês anterior guardou de cada UF.
func ufsDoMesAnterior(ctx context.Context, tx pgx.Tx, mes time.Time, loja uuid.UUID) ([]resumoUF, error) {
	var bruto []byte
	err := tx.QueryRow(ctx, `SELECT resumo->'difal_st' FROM contab_geracoes WHERE tipo = 'sped_icms_ipi' AND loja_id = $1 AND competencia = $2::date
		AND (resumo->>'bloqueantes')::int = 0 ORDER BY created_at DESC LIMIT 1`, loja, mes.AddDate(0, -1, 0).Format("2006-01-02")).Scan(&bruto)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil || len(bruto) == 0 {
		return nil, err
	}
	var out []resumoUF
	err = db.DecodificarJSON(bruto, &out, "contab_geracoes.resumo")
	return out, err
}
