package acesso

// custo-58: o que sai do serializador com etiqueta «sensivel» já vem sem o valor; aqui ficam os dois caminhos que ele não alcança —
// o documento pronto (PDF, XML) e a quantia escrita numa mensagem.

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// CustoOcultoEm diz se, nas restrições de campo dadas, o custo não pode ser mostrado.
func CustoOcultoEm(campos map[string]string) bool {
	modo, ok := campos[ClasseCusto]
	return ok && modo != CampoVer
}

// CustoOculto é o mesmo para quem está no contexto.
func CustoOculto(ctx context.Context) bool { return CustoOcultoEm(authctx.Atual(ctx).Campos) }

// ErrCustoOculto é a recusa de quem não vê o custo a gravar ou usar um. Com 422, e não 403: na execução de um pedido aprovado, o 403
// o devolveria à fila.
var ErrCustoOculto = apperr.InvalidMsg("O seu acesso não permite ver o custo; por isso não é possível informá-lo nem usá-lo. Deixe em branco os campos de custo, de margem e de preço de fornecedor: o que já está gravado é mantido.")

// RecusarCusto recusa o custo, a margem ou o preço de fornecedor que quem não vê o custo preencheu: gravado, trocaria às cegas o que
// está lá (ou entregaria o custo pelo preço calculado sobre ele). Em branco, nada é recusado.
func RecusarCusto(oculto bool, preenchidos ...string) error {
	if oculto && slices.ContainsFunc(preenchidos, func(v string) bool { return strings.TrimSpace(v) != "" }) {
		return ErrCustoOculto
	}
	return nil
}

// CamposDoPedidoAprovado são as restrições com que se executa o pedido de um agente: as de quem aprova somadas às de quem pediu (a máscara
// que o agente recebeu não vira dado), menos no custo. Ali vale só o que o agente via (regra de campo e perfil de IA): os argumentos são o
// conteúdo aprovado, e um aprovador sem custo não os troca, em parte, pelo que está gravado.
func CamposDoPedidoAprovado(ctx context.Context, q consultaUma, p authctx.Principal, solicitante, loja uuid.UUID, agora time.Time) (map[string]string, error) {
	doAutor, err := CamposDaPessoa(ctx, q, p, solicitante, agora)
	if err != nil {
		return nil, err
	}
	doAgente := doAutor
	if ModoEm(p.AcessoModos, "ia") == ModoAtivo {
		perfil, err := LerPerfilIA(ctx, q, p.TenantID, solicitante, loja, agora)
		if err != nil {
			return nil, err
		}
		doAgente = JuntarCampos(doAgente, perfil.campos)
	}
	out := map[string]string{}
	maps.Copy(out, JuntarCampos(p.Campos, doAutor))
	delete(out, ClasseCusto)
	if modo, ok := doAgente[ClasseCusto]; ok {
		out[ClasseCusto] = modo
	}
	return out, nil
}

// ExigirCusto recusa o documento que leva preços de custo a quem tem o campo «custo» oculto.
func ExigirCusto(ctx context.Context) error {
	if !CustoOculto(ctx) {
		return nil
	}
	return apperr.Forbidden("Este documento mostra preços de custo, que estão ocultos para você.")
}

// SemCusto diz, das pessoas dadas, quem tem o campo «custo» oculto: para o que sai sem a pessoa logada (aviso do sino, link de
// aprovação). Sem o módulo «ativo», ninguém.
func SemCusto(ctx context.Context, q consultaUma, tenant uuid.UUID, pessoas []uuid.UUID) (map[uuid.UUID]bool, error) {
	var modos map[string]string
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM acesso_config), '{}')`).Scan(&modos); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	if ModoEm(modos, ModuloDaClasse(ClasseCusto)) != ModoAtivo {
		return out, nil
	}
	for _, p := range pessoas {
		regras, _, err := LerRegrasCampo(ctx, q, tenant, p, time.Now())
		if err != nil {
			return nil, err
		}
		if ResolverCampos(regras)[ClasseCusto] == CampoOcultar {
			out[p] = true
		}
	}
	return out, nil
}

var reQuantia = regexp.MustCompile(`R\$\s*-?\d[\d.]*,\d{2}`)

// TextoSemQuantias troca as quantias de um texto por «R$ —».
func TextoSemQuantias(s string) string { return reQuantia.ReplaceAllLiteralString(s, "R$ —") }

type chaveComQuantias struct{}

// ComQuantias é o contexto da execução do pedido de um agente: ali o custo é o do agente, mas a recusa é gravada inteira, porque quem a
// lê depois pode vê-lo. Quem não vê perde as quantias na leitura.
func ComQuantias(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveComQuantias{}, true)
}

// OcultaQuantias diz se a mensagem escrita agora tem de sair sem as quantias.
func OcultaQuantias(ctx context.Context) bool {
	integral, _ := ctx.Value(chaveComQuantias{}).(bool)
	return !integral && CustoOculto(ctx)
}

// SemQuantias tira as quantias da mensagem de erro de quem não vê o custo: «A compra é de R$ 677,62» devolveria o que a tela esconde.
func SemQuantias(ctx context.Context, err error) error {
	if err == nil || !OcultaQuantias(ctx) {
		return err
	}
	var e *apperr.Error
	if errors.As(err, &e) {
		// só escreve o que muda: o erro pode ser um valor compartilhado do pacote que o criou
		if msg := TextoSemQuantias(e.Msg); msg != e.Msg {
			e.Msg = msg
		}
		for k, v := range e.Fields {
			e.Fields[k] = TextoSemQuantias(v)
		}
	}
	return err
}
