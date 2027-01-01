package iam

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
)

// PERM-25b: limites próprios da delegação. Só chaves numéricas que o sistema confere, de um módulo em que há ação delegada, e nunca mais
// folgados que os que o delegante tem agora; mudança posterior do delegante continua valendo, porque o motor fica com o mais restritivo dos
// dois a cada uso (platform/acesso/delegacao.go).

// moduloDelegado diz se alguma ação delegada cobre o módulo da chave de limite (mesma regra de delegantesDoModulo).
func moduloDelegado(acoes []string, modulo string) bool {
	return slices.ContainsFunc(acoes, func(a string) bool {
		return a == "*" || acesso.ModuloDe(acesso.Acao(a)) == modulo || strings.HasSuffix(a, ".*") && strings.HasPrefix(modulo, strings.TrimSuffix(a, ".*"))
	})
}

func (s *Service) limitesDaDelegacao(ctx context.Context, tx pgx.Tx, de uuid.UUID, acoes []string, in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	f := apperr.Fields{}
	for _, chave := range slices.Sorted(maps.Keys(in)) {
		texto := in[chave]
		if strings.TrimSpace(texto) == "" {
			continue
		}
		campo := "limites." + chave
		info, ok := acesso.InfoLimite(chave)
		if !ok || info.Tipo != acesso.TipoLimiteNumero || !info.Aplicada {
			f.Add(campo, "Limite desconhecido.")
			continue
		}
		if !moduloDelegado(acoes, acesso.ModuloDoLimite(chave)) {
			f.Add(campo, "Este limite não se aplica às ações delegadas.")
			continue
		}
		valor := num.Dec(f, campo, texto)
		if valor.IsNegative() {
			f.Add(campo, "Informe um valor a partir de zero.")
			continue
		}
		m, err := acesso.ResolverLimitesDaPessoa(ctx, tx, authctx.Atual(ctx).TenantID, de, uuid.Nil, []string{chave}, s.Now())
		if err != nil {
			return nil, err
		}
		ef := m[chave]
		for _, l := range []*decimal.Decimal{ef.Livre, ef.Teto} {
			if l == nil {
				continue
			}
			if info.Direcao == acesso.DirecaoMin && valor.LessThan(*l) || info.Direcao != acesso.DirecaoMin && valor.GreaterThan(*l) {
				f.Add(campo, "A delegação não pode conceder mais do que o delegante possui.")
			}
		}
		out[chave] = valor.String()
	}
	return out, f.Err()
}
