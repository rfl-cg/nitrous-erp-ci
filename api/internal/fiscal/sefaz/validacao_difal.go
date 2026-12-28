package sefaz

import (
	"fmt"
	"slices"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/fiscal"
)

// ValidarCalculoDIFAL permite validar antes de reservar o envio. Também é
// chamada pelo gerador, protegendo os demais consumidores do motor.
func ValidarCalculoDIFAL(n fiscal.Nota) error {
	for i, it := range n.Itens {
		if err := validarNA1510(n, it); err != nil {
			return fmt.Errorf("item %d: %w", i+1, err)
		}
	}
	return nil
}

// NA15-10 da NT 2020.005 v1.21: aplica-se a saída modelo 55/CST 00 com
// ICMSUFDest. O motor informa partilha de 100%. Não substitui cálculo nem
// reinterpreta benefícios; impede transmitir rascunhos com valores incoerentes.
func validarNA1510(n fiscal.Nota, it fiscal.Item) error {
	if err := validarDIFALGeral(n, it); err != nil {
		return err
	}
	if n.Modelo != 55 || n.TipoOperacao != 1 || it.ICMS.CST != "00" || it.DIFAL == nil {
		return nil
	}
	d := it.DIFAL
	valores := make([]decimal.Decimal, 0, 5)
	for _, s := range []string{d.Base, d.AliquotaDestino, it.ICMS.Base, d.AliquotaInterestadual, d.ValorDestino} {
		if s == "" {
			s = "0.00" // mesmo padrão de dinheiro() na serialização
		}
		v, err := decimal.NewFromString(s)
		if err != nil {
			return fmt.Errorf("valor decimal inválido no DIFAL")
		}
		valores = append(valores, v)
	}
	// Nota de rodapé (*4): arredondar cada multiplicação em duas casas e
	// admitir diferença de R$ 0,01. Resultado negativo é informado como zero.
	divisor := decimal.NewFromInt(100)
	destino := valores[0].Mul(valores[1]).Div(divisor).Round(2)
	interestadual := valores[2].Mul(valores[3]).Div(divisor).Round(2)
	esperado := destino.Sub(interestadual)
	if esperado.IsNegative() {
		esperado = decimal.Zero
	}
	if valores[4].Sub(esperado).Abs().GreaterThan(decimal.RequireFromString("0.01")) {
		return fmt.Errorf("DIFAL divergente da fórmula NA15-10 (rejeição 815): recalcule o rascunho antes de emitir")
	}
	return nil
}

// validarDIFALGeral vale para qualquer CST/CSOSN: o grupo ICMSUFDest só existe na
// NF-e de saída interestadual (rejeição 695 se informado indevidamente) e a alíquota
// interestadual é 4%, 7% ou 12% (rejeição 693); valores não podem ser negativos.
func validarDIFALGeral(n fiscal.Nota, it fiscal.Item) error {
	d := it.DIFAL
	if d == nil {
		return nil
	}
	if n.Emitente.CRT == 1 {
		return fmt.Errorf("emitente do Simples Nacional não informa ICMSUFDest (ADI 5464 e ADI 5469 do STF, que invalidaram a cláusula nona do Convênio ICMS 93/2015)")
	}
	if n.Modelo != 55 || n.Destino != 2 || n.ConsumidorFinal != 1 || n.Destinatario == nil || n.Destinatario.IndicadorIE != 9 {
		return fmt.Errorf("ICMSUFDest só vale na NF-e interestadual (idDest 2) para consumidor final não contribuinte (indFinal 1, indIEDest 9) (rejeição 695)")
	}
	inter, err := decimal.NewFromString(d.AliquotaInterestadual)
	if err != nil || !(inter.Equal(decimal.NewFromInt(4)) || inter.Equal(decimal.NewFromInt(7)) || inter.Equal(decimal.NewFromInt(12))) {
		return fmt.Errorf("pICMSInter deve ser 4%%, 7%% ou 12%% (rejeição 693)")
	}
	// Rejeição 697: 4% só para mercadoria importada (origens 1, 2, 3 e 8; Resolução do Senado 13/2012); 7% ou 12% nos demais casos.
	if importado := slices.Contains([]int{1, 2, 3, 8}, it.ICMS.Origem); importado != inter.Equal(decimal.NewFromInt(4)) {
		return fmt.Errorf("pICMSInter incompatível com a origem da mercadoria: 4%% só para importada (origem 1, 2, 3 ou 8), 7%% ou 12%% nos demais casos (rejeição 697)")
	}
	for _, s := range []string{d.Base, d.BaseFCP, d.AliquotaDestino, d.AliquotaFCP, d.ValorDestino, d.ValorFCP} {
		if s == "" {
			continue
		}
		if v, err := decimal.NewFromString(s); err != nil || v.IsNegative() {
			return fmt.Errorf("valor inválido no ICMSUFDest")
		}
	}
	return nil
}
