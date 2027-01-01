package perms

import (
	"context"
	"strings"
)

// SAAS-03: o bloqueio de serviços fora do plano recusa criar e usar coisa nova. Excluir, cancelar, encerrar, consultar, revogar, pausar e as
// obrigações sobre documento já emitido continuam sempre possíveis, mesmo quando pedem a permissão de editar ou de emitir. Quem faz uma
// operação dessas marca a conferência: perms.Require(perms.SemPlano(ctx), …). A permissão da pessoa vale igual; só o plano não é conferido
// (nem observado). Marque só a chamada do Require: não guarde o contexto marcado para usar adiante. A guarda
// internal/arquitetura.TestRetiradaNaoDependeDoPlano reprova operação nova desse tipo sem a marca.

type chaveSemPlano struct{}

// SemPlano devolve o contexto cuja conferência de permissão não olha o plano da empresa.
func SemPlano(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveSemPlano{}, true)
}

// SemPlanoSe é o SemPlano das operações que só às vezes retiram (pausar, e não retomar).
func SemPlanoSe(ctx context.Context, retira bool) context.Context {
	if retira {
		return SemPlano(ctx)
	}
	return ctx
}

func semPlano(ctx context.Context) bool { v, _ := ctx.Value(chaveSemPlano{}).(bool); return v }

// FerramentaSemPlano diz se a ferramenta (MCP e Assistente) só retira, consulta ou envia documento já emitido. As conferências que acontecem
// antes do service (porteiro da aprovação e proposta do Assistente) usam esta regra; sem ela o porteiro trataria o serviço fora do plano
// como falta de permissão e deixaria a chamada passar sem aprovação.
func FerramentaSemPlano(nome string, args map[string]any) bool {
	for _, prefixo := range []string{"cancelar_", "excluir_", "apagar_", "remover_", "encerrar_", "consultar_", "conferir_", "conciliar_", "desfazer_"} {
		if strings.HasPrefix(nome, prefixo) {
			return true
		}
	}
	switch nome {
	case "enviar_nfse_email", "enviar_nota_fiscal_email":
		return true
	case "pausar_anuncio_canal": // a mesma ferramenta retoma
		return args["pausada"] == true
	case "lote_anuncios_canais":
		return args["acao"] == "pausar"
	}
	return false
}
