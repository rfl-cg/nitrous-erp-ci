package notificacoes

import (
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
)

// textosDaMensalidade são o título e o texto do sino para a cobrança do próprio Nitrous (SAAS-06).
func textosDaMensalidade(tipo, valor, vencimento, motivo string) (string, string) {
	quanto := ""
	if v, err := decimal.NewFromString(valor); err == nil {
		quanto = " de " + br.Reais(v)
	}
	switch tipo {
	case eventos.MensalidadeAVencer:
		return "Mensalidade do Nitrous ERP a vencer", "Mensalidade" + quanto + " com vencimento em " + br.DataBR(vencimento) + "."
	case eventos.MensalidadeVencida:
		return "Mensalidade do Nitrous ERP: vencimento", "Mensalidade" + quanto + " com vencimento em " + br.DataBR(vencimento) + " sem pagamento confirmado."
	case eventos.MensalidadePaga:
		return "Pagamento da mensalidade confirmado", "Pagamento" + quanto + " da mensalidade do Nitrous ERP confirmado."
	case eventos.MensalidadeAcessoRestrito:
		if motivo == "cancelamento" {
			return "Acesso somente para consulta", "A assinatura cancelada chegou ao fim do período pago. Os dados estão armazenados."
		}
		return "Acesso somente para consulta", "Há uma mensalidade em atraso. Os dados estão armazenados. Regularize em Meu plano."
	}
	return "Acesso restabelecido", "O acesso completo da empresa foi restabelecido."
}
