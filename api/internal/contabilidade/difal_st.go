package contabilidade

// SPED-55: o que a EFD ICMS/IPI precisa para o E200 (ST) e o E300 (DIFAL e FCP do destino) e que não sai das notas: guias,
// inscrições de substituto, saldos anteriores e ajustes. Só vale com a chave fiscal_lojas.efd_difal_st ligada na loja.

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	IEST            string `json:"ie_st,omitempty" required:"false" doc:"Inscrição estadual de substituto tributário nesta UF (registro 0015); vazio: a do SPED anterior" jsonschema:"inscrição estadual de substituto nesta UF (registro 0015); vazio: a do SPED anterior gerado neste sistema"`
	RemoverIEST     bool   `json:"remover_ie_st,omitempty" required:"false" doc:"A inscrição de substituto desta UF acabou: não carrega a do SPED anterior" jsonschema:"marque quando a inscrição de substituto desta UF acabou: não carrega a do SPED anterior"`
	STCodReceita    string `json:"st_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do ICMS-ST (E250)" jsonschema:"COD_REC da guia do ICMS-ST (E250)"`
	STVencimento    string `json:"st_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do ICMS-ST" jsonschema:"vencimento AAAA-MM-DD da guia do ICMS-ST"`
	DIFALCodReceita string `json:"difal_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do DIFAL (E316)" jsonschema:"COD_REC da guia do DIFAL (E316)"`
	DIFALVencimento string `json:"difal_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do DIFAL" jsonschema:"vencimento AAAA-MM-DD da guia do DIFAL"`
	FCPCodReceita   string `json:"fcp_cod_receita,omitempty" required:"false" doc:"COD_REC da guia do FCP do destino (E316)" jsonschema:"COD_REC da guia do FCP do destino (E316)"`
	FCPVencimento   string `json:"fcp_vencimento,omitempty" required:"false" doc:"AAAA-MM-DD da guia do FCP do destino" jsonschema:"vencimento AAAA-MM-DD da guia do FCP do destino"`
	SaldoST         string `json:"saldo_credor_st,omitempty" required:"false" doc:"Saldo credor anterior da ST; vazio: o do SPED do mês anterior" jsonschema:"saldo credor anterior da ST; vazio: o do SPED do mês anterior gerado neste sistema sem pendências (sem ele, informe; 0 se não houver)"`
	SaldoDIFAL      string `json:"saldo_credor_difal,omitempty" required:"false" doc:"Saldo credor anterior do DIFAL; vazio: o do SPED do mês anterior" jsonschema:"saldo credor anterior do DIFAL; vazio: o do SPED do mês anterior gerado neste sistema sem pendências"`
	SaldoFCP        string `json:"saldo_credor_fcp,omitempty" required:"false" doc:"Saldo credor anterior do FCP; vazio: o do SPED do mês anterior" jsonschema:"saldo credor anterior do FCP do destino; vazio: o do SPED do mês anterior gerado neste sistema sem pendências"`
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
	Documentos []ContabAjusteDoc `json:"documentos,omitempty" required:"false" maxItems:"200" jsonschema:"notas do mês vinculadas ao ajuste (opcional)"`
}

// resumoUF é o que a geração guarda de cada UF: o saldo credor do mês seguinte e a inscrição de substituto saem daqui; o saldo
// anterior que o arquivo usou é o que as telas de conferência do mês repetem.
type resumoUF struct {
	UF            string `json:"uf"`
	IEST          string `json:"iest,omitempty"`
	STRecolher    string `json:"st_recolher"`
	STSaldo       string `json:"st_saldo"`
	DIFALRecolher string `json:"difal_recolher"`
	DIFALSaldo    string `json:"difal_saldo"`
	FCPRecolher   string `json:"fcp_recolher"`
	FCPSaldo      string `json:"fcp_saldo"`
	STAnterior    string `json:"st_anterior"`
	DIFALAnterior string `json:"difal_anterior"`
	FCPAnterior   string `json:"fcp_anterior"`
}

func resumoDasUFs(ufs []sped.ApuracaoUF) []resumoUF {
	out := make([]resumoUF, len(ufs))
	for i, u := range ufs {
		out[i] = resumoUF{UF: u.UF, IEST: u.IEST,
			STRecolher: u.ST.TotalRecolhimento.StringFixed(2), STSaldo: u.ST.CredorTransportar.StringFixed(2),
			DIFALRecolher: u.DIFAL.TotalRecolhimento.StringFixed(2), DIFALSaldo: u.DIFAL.CredorTransportar.StringFixed(2),
			FCPRecolher: u.FCP.TotalRecolhimento.StringFixed(2), FCPSaldo: u.FCP.CredorTransportar.StringFixed(2),
			STAnterior: u.ST.Anterior.StringFixed(2), DIFALAnterior: u.DIFAL.Anterior.StringFixed(2), FCPAnterior: u.FCP.Anterior.StringFixed(2)}
	}
	return out
}

// auditoriaEFD: a loja e o que o contador digitou que muda o imposto (ajustes, saldos anteriores e inscrições de substituto).
func auditoriaEFD(in ContabParamsSPED) map[string]any {
	a := map[string]any{"loja": in.LojaID}
	var ajustes, ufs []map[string]any
	for _, x := range in.Ajustes {
		ajustes = append(ajustes, map[string]any{"codigo": x.Codigo, "valor": x.Valor})
	}
	for _, x := range in.UFs {
		m := map[string]any{}
		for chave, v := range map[string]string{"saldo_credor_st": x.SaldoST, "saldo_credor_difal": x.SaldoDIFAL, "saldo_credor_fcp": x.SaldoFCP, "ie_st": x.IEST} {
			if strings.TrimSpace(v) != "" {
				m[chave] = v
			}
		}
		if x.RemoverIEST {
			m["remover_ie_st"] = true
		}
		if len(m) > 0 {
			m["uf"] = x.UF
			ufs = append(ufs, m)
		}
	}
	if ajustes != nil {
		a["ajustes"] = ajustes
	}
	if ufs != nil {
		a["informado_por_uf"] = ufs
	}
	return a
}

const msgApuracaoDesligada = "A apuração do DIFAL e da ST na EFD está desativada nesta loja (um administrador pode ativá-la em Fiscal › Impostos e certificado › Configurações)."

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

// Posições de saldosInformados.
const (
	saldoDaST = iota
	saldoDoDIFAL
	saldoDoFCP
)

// saldosInformados diz quais saldos anteriores de uma UF vieram no pedido (zero também vale).
type saldosInformados [3]bool

// apuracaoDifalST monta a entrada do E200 e do E300: o que o SPED anterior deixou (saldo credor e inscrição de substituto), o que
// veio no pedido por cima e os ajustes ligados às notas do mês. As pendências avisam quando o saldo anterior não é conhecido.
func apuracaoDifalST(ctx context.Context, tx pgx.Tx, mes time.Time, in ContabParamsSPED, e sped.Entrada) (*sped.DifalST, []sped.PendenciaSPED, error) {
	ufs := map[string]*sped.ParamsUF{}
	de := func(uf string) *sped.ParamsUF {
		p := ufs[uf]
		if p == nil {
			p = &sped.ParamsUF{UF: uf}
			ufs[uf] = p
		}
		return p
	}
	hist, err := historicoDasUFs(ctx, tx, mes, in.LojaID)
	if err != nil {
		return nil, nil, err
	}
	// a inscrição de substituto não muda de um mês para o outro; o saldo só vale o do mês anterior
	for _, a := range hist.ufs {
		p := de(a.UF)
		p.IEST = a.IEST
		if hist.doMesAnterior {
			p.SaldoST, p.SaldoDIFAL, p.SaldoFCP = num.DecOuZero(a.STSaldo), num.DecOuZero(a.DIFALSaldo), num.DecOuZero(a.FCPSaldo)
		}
	}
	informados := map[string]saldosInformados{}
	var declarado []resumoUF
	if in.conferencia {
		declarado, err = ufsDoSPEDDoMes(ctx, tx, mes, in.LojaID)
		if err != nil {
			return nil, nil, err
		}
	}
	if declarado != nil {
		todos := saldosInformados{true, true, true}
		for _, a := range hist.ufs {
			*de(a.UF) = sped.ParamsUF{UF: a.UF}
			informados[a.UF] = todos
		}
		for _, a := range declarado {
			p := de(a.UF)
			p.IEST, p.SaldoST, p.SaldoDIFAL, p.SaldoFCP = a.IEST, num.DecOuZero(a.STAnterior), num.DecOuZero(a.DIFALAnterior), num.DecOuZero(a.FCPAnterior)
			informados[a.UF] = todos
		}
	}
	vistas := map[string]bool{}
	for _, x := range in.UFs {
		uf := strings.ToUpper(strings.TrimSpace(x.UF))
		if !br.UFValida(uf) || vistas[uf] {
			return nil, nil, apperr.Invalid(map[string]string{"ufs": "Informe cada UF uma vez, pela sigla."})
		}
		vistas[uf] = true
		p := de(uf)
		ie, texto := br.Digits(x.IEST), strings.TrimSpace(x.IEST)
		switch {
		case x.RemoverIEST && texto != "":
			return nil, nil, apperr.Invalid(map[string]string{"ufs": "Informe a inscrição de substituto de " + uf + " ou marque que ela acabou, não os dois."})
		case x.RemoverIEST:
			p.IEST = ""
		case texto != "":
			if len(ie) < 2 || len(ie) > 14 {
				return nil, nil, apperr.Invalid(map[string]string{"ufs": "A inscrição estadual de substituto de " + uf + " deve ter de 2 a 14 dígitos."})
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
					return nil, nil, apperr.Invalid(map[string]string{"ufs": "Vencimento do " + g.nome + " de " + uf + ": " + br.MsgDataCurta})
				}
				g.destino.Vencimento = t
			}
		}
		var vieram saldosInformados
		for i, s := range []struct {
			texto   string
			destino *decimal.Decimal
		}{saldoDaST: {x.SaldoST, &p.SaldoST}, saldoDoDIFAL: {x.SaldoDIFAL, &p.SaldoDIFAL}, saldoDoFCP: {x.SaldoFCP, &p.SaldoFCP}} {
			if strings.TrimSpace(s.texto) == "" {
				continue
			}
			v, ok := num.Texto(s.texto)
			if !ok || v.IsNegative() {
				return nil, nil, apperr.Invalid(map[string]string{"ufs": "O saldo credor anterior de " + uf + " deve ser um valor não negativo."})
			}
			*s.destino, vieram[i] = v.Round(2), true
		}
		informados[uf] = vieram
	}
	out := &sped.DifalST{}
	for _, p := range ufs {
		out.UFs = append(out.UFs, *p)
	}
	slices.SortFunc(out.UFs, func(a, b sped.ParamsUF) int { return strings.Compare(a.UF, b.UF) })
	out.Ajustes, err = ajustesDaApuracao(in.Ajustes, e.Estab.UF, e.Docs)
	if err != nil {
		return nil, nil, err
	}
	e.DifalST = out
	pend := pendenciasDoSaldoAnterior(mes, hist, informados, sped.Apurar(e))
	if declarado != nil {
		// o mês já foi declarado sem pendências: só sobra o bloqueio de uma UF que apareceu depois
		pend = slices.DeleteFunc(pend, func(p sped.PendenciaSPED) bool { return p.Gravidade != sped.Bloqueante })
	}
	return out, pend, nil
}

// pendenciasDoSaldoAnterior: sem o SPED do mês anterior com a apuração, o saldo nunca vira zero calado. Na primeira apuração da loja
// é um aviso; com apuração antes (mês pulado ou só com pendências), o saldo é desconhecido e cada UF precisa dele no pedido.
func pendenciasDoSaldoAnterior(mes time.Time, h historicoUF, informados map[string]saldosInformados, ufs []sped.ApuracaoUF) []sped.PendenciaSPED {
	anterior := mes.AddDate(0, -1, 0).Format("01/2006")
	if h.doMesAnterior {
		if h.maisNova.IsZero() {
			return nil
		}
		return []sped.PendenciaSPED{{Gravidade: sped.Aviso, Codigo: "saldo_uf_anterior",
			Texto: "O saldo credor por UF vem do SPED de " + anterior + " sem pendências, mas há uma geração mais nova de " + h.maisNova.Format("01/2006") +
				" que não entrou nele (retificação com pendências ou de mês anterior): confira os saldos ou gere " + anterior + " novamente."}}
	}
	if h.competencia.IsZero() {
		return []sped.PendenciaSPED{{Gravidade: sped.Aviso, Codigo: "saldo_uf_anterior",
			Texto: "Primeira apuração do DIFAL e da ST desta loja aqui: o saldo credor anterior por UF foi tomado como zero e não há inscrição de substituto de antes. Se houver saldo de " + anterior + " ou inscrição, informe por UF antes de gerar."}}
	}
	de := h.competencia.Format("01/2006")
	out := []sped.PendenciaSPED{{Gravidade: sped.Aviso, Codigo: "saldo_uf_anterior",
		Texto: "Não há SPED de " + anterior + " gerado aqui sem pendências com a apuração do DIFAL e da ST. As inscrições de substituto vieram do SPED de " + de + ": confira. Se havia saldo credor, informe por UF."}}
	ultimo := map[string]resumoUF{}
	precisa := map[string]saldosInformados{}
	for _, a := range h.ufs {
		ultimo[a.UF] = a
		precisa[a.UF] = saldosInformados{num.DecOuZero(a.STSaldo).IsPositive(), num.DecOuZero(a.DIFALSaldo).IsPositive(), num.DecOuZero(a.FCPSaldo).IsPositive()}
	}
	for _, u := range ufs {
		n := precisa[u.UF]
		n[saldoDaST] = n[saldoDaST] || u.TemST
		n[saldoDoDIFAL] = n[saldoDoDIFAL] || u.TemDIFAL
		n[saldoDoFCP] = n[saldoDoFCP] || u.TemDIFAL
		precisa[u.UF] = n
	}
	for _, uf := range slices.Sorted(maps.Keys(precisa)) {
		var faltam []string
		for i, nome := range []string{saldoDaST: "ST", saldoDoDIFAL: "DIFAL", saldoDoFCP: "FCP"} {
			if precisa[uf][i] && !informados[uf][i] {
				faltam = append(faltam, nome)
			}
		}
		if len(faltam) == 0 {
			continue
		}
		texto := fmt.Sprintf("O saldo credor anterior de %s não é conhecido: gere o SPED de %s sem pendências ou informe o saldo de %s (0 se não houver).", uf, anterior, strings.Join(faltam, ", "))
		if a, ok := ultimo[uf]; ok {
			texto += fmt.Sprintf(" O último conhecido (%s) era ST R$ %s, DIFAL R$ %s e FCP R$ %s.", de,
				sped.Val(num.DecOuZero(a.STSaldo)), sped.Val(num.DecOuZero(a.DIFALSaldo)), sped.Val(num.DecOuZero(a.FCPSaldo)))
		}
		out = append(out, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "saldo_uf_desconhecido", Referencia: uf, Texto: texto})
	}
	return out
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

// historicoUF é o que o SPED já gerado aqui com a apuração deixou das UFs antes do mês.
type historicoUF struct {
	ufs           []resumoUF
	competencia   time.Time // de quando é; zero = nunca houve apuração
	doMesAnterior bool      // é o mês anterior, sem pendências: os saldos valem
	maisNova      time.Time // competência de uma geração posterior àquela que não entrou na conta; zero = nenhuma
}

// historicoDasUFs lê a geração mais nova sem pendências, do mês mais recente; só na falta dela, uma com pendências.
func historicoDasUFs(ctx context.Context, tx pgx.Tx, mes time.Time, loja uuid.UUID) (historicoUF, error) {
	var h historicoUF
	var bruto []byte
	var semPendencia bool
	var quando time.Time
	err := tx.QueryRow(ctx, `SELECT resumo->'difal_st', competencia, (resumo->>'bloqueantes')::int = 0, created_at FROM contab_geracoes
		WHERE tipo = 'sped_icms_ipi' AND loja_id = $1 AND competencia < $2::date AND resumo->'difal_st' IS NOT NULL
		ORDER BY (resumo->>'bloqueantes')::int = 0 DESC, competencia DESC, created_at DESC LIMIT 1`, loja, mes.Format("2006-01-02")).Scan(&bruto, &h.competencia, &semPendencia, &quando)
	if errors.Is(err, pgx.ErrNoRows) {
		return historicoUF{}, nil
	}
	if err != nil {
		return h, err
	}
	h.doMesAnterior = semPendencia && h.competencia.Format("2006-01") == mes.AddDate(0, -1, 0).Format("2006-01")
	if err = db.DecodificarJSON(bruto, &h.ufs, "contab_geracoes.resumo"); err != nil || !h.doMesAnterior {
		return h, err
	}
	// gerado depois do que valeu: o mês anterior de novo (só pode ser com pendências, senão valeria) ou um mês mais antigo
	err = tx.QueryRow(ctx, `SELECT competencia FROM contab_geracoes WHERE tipo = 'sped_icms_ipi' AND loja_id = $1 AND competencia <= $2::date
		AND resumo->'difal_st' IS NOT NULL AND created_at > $3 ORDER BY created_at DESC LIMIT 1`, loja, h.competencia.Format("2006-01-02"), quando).Scan(&h.maisNova)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return h, err
}

// ufsDoSPEDDoMes: o que o último SPED sem pendências do próprio mês declarou por UF; nil = não há.
func ufsDoSPEDDoMes(ctx context.Context, tx pgx.Tx, mes time.Time, loja uuid.UUID) ([]resumoUF, error) {
	var bruto []byte
	err := tx.QueryRow(ctx, `SELECT resumo->'difal_st' FROM contab_geracoes WHERE tipo = 'sped_icms_ipi' AND loja_id = $1 AND competencia = $2::date
		AND (resumo->>'bloqueantes')::int = 0 AND resumo->'difal_st' IS NOT NULL ORDER BY created_at DESC LIMIT 1`, loja, mes.Format("2006-01-02")).Scan(&bruto)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := []resumoUF{}
	err = db.DecodificarJSON(bruto, &out, "contab_geracoes.resumo")
	return out, err
}
