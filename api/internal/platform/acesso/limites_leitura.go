package acesso

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Leitura dos limites no banco e a decisão por modo (PERM-08, permissoes-v2.md §25.3): em compat vale só a regra de hoje, sem ler a tabela
// `limites`; em sombra calcula o limite novo, compara e grava a divergência, mas APLICA a regra de hoje; em ativo aplica o limite novo.

// ConsultaLimites é o que a leitura precisa de uma transação da empresa (pgx.Tx serve).
type ConsultaLimites interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const sqlLinhasLimite = `SELECT id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, teto, niveis, origem = 'legado', lista_livre, lista_aprovacao
	FROM limites WHERE chave = ANY($1) AND (vigencia IS NULL OR vigencia @> $2::date)`

// LerLinhasLimite lê as linhas vigentes das chaves, na empresa da transação (RLS).
func LerLinhasLimite(ctx context.Context, q ConsultaLimites, chaves []string, hoje time.Time) ([]LinhaLimite, error) {
	rows, err := q.Query(ctx, sqlLinhasLimite, chaves, hoje)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinhaLimite, error) {
		var l LinhaLimite
		var niveis []byte
		err := r.Scan(&l.ID, &l.SujeitoTipo, &l.SujeitoID, &l.Chave, &l.Papel, &l.Livre, &l.Teto, &niveis, &l.Legado, &l.ListaLivre, &l.ListaAprovacao)
		l.Niveis = json.RawMessage(niveis)
		return l, err
	})
}

// diaDeHoje é a data civil de Brasília (a empresa vive nesse fuso); a vigência de um limite é por data.
func diaDeHoje(agora time.Time) time.Time { return br.DiaEmBrasilia(agora) }

// LerEntradaLimite lê o que a resolução precisa da pessoa: os grupos dela e as linhas das chaves (sem chaves = todo o catálogo).
func LerEntradaLimite(ctx context.Context, q ConsultaLimites, tenant, usuario, loja uuid.UUID, chaves []string, agora time.Time) (EntradaLimite, error) {
	if len(chaves) == 0 {
		for _, c := range CatalogoLimites() {
			chaves = append(chaves, c.Chave)
		}
	}
	cam, _, err := LerCamadas(ctx, q, usuario, agora)
	if err != nil {
		return EntradaLimite{}, err
	}
	linhas, err := LerLinhasLimite(ctx, q, chaves, diaDeHoje(agora))
	if err != nil {
		return EntradaLimite{}, err
	}
	return EntradaLimite{Usuario: usuario, Empresa: tenant, Loja: loja, Grupos: cam.Grupos, Linhas: linhas}, nil
}

// SoLegado é a mesma entrada só com o espelho do cadastro antigo (desconto máximo, alçada): o que vale hoje, antes de o módulo ser ativado.
func (e EntradaLimite) SoLegado() EntradaLimite {
	out := EntradaLimite{Usuario: e.Usuario, Empresa: e.Empresa, Loja: e.Loja}
	for _, l := range e.Linhas {
		if l.Legado {
			out.Linhas = append(out.Linhas, l)
		}
	}
	return out
}

// ResolverLimitesDaPessoa resolve várias chaves de uma vez para a pessoa (grupos e linhas lidos uma vez). Sem chaves = todo o catálogo.
// Ignora o modo: quem decide o que vale é LimiteEmVigor; a tela de administração mostra o efeito do que está configurado.
func ResolverLimitesDaPessoa(ctx context.Context, q ConsultaLimites, tenant, usuario, loja uuid.UUID, chaves []string, agora time.Time) (map[string]LimiteEfetivo, error) {
	e, err := LerEntradaLimite(ctx, q, tenant, usuario, loja, chaves, agora)
	if err != nil {
		return nil, err
	}
	out := map[string]LimiteEfetivo{}
	for _, i := range CatalogoLimites() {
		if len(chaves) > 0 && !slices.Contains(chaves, i.Chave) {
			continue
		}
		out[i.Chave] = ResolverLimite(e, i)
	}
	if err := comLimitesDosDelegantes(ctx, q, tenant, usuario, loja, agora, out); err != nil { // PERM-25: a delegação não dá limite maior
		return nil, err
	}
	return out, nil
}

// ModoDoLimite é o modo do motor para a chave de limite na empresa do principal (o do módulo da chave, senão o do «*», senão compat).
func ModoDoLimite(modos map[string]string, chave string) Modo {
	return ModoEm(modos, ModuloDe(Acao(chave)))
}

// LimiteEmVigor devolve o limite que vale agora para o principal e a chave: a regra de hoje (compat, montada pelo chamador a partir das
// colunas antigas) em compat e em sombra, e o limite resolvido pela configuração nova em ativo. Em sombra grava a divergência quando o novo
// diferir. Quem não é pessoa (contador) ou o motor forçado a compat devolve sempre a regra de hoje. Erro de leitura da configuração nova
// nunca derruba a operação em sombra (vale a regra de hoje); em ativo é devolvido.
func LimiteEmVigor(ctx context.Context, q ConsultaLimites, p authctx.Principal, loja uuid.UUID, chave string, compat LimiteEfetivo, agora time.Time) (LimiteEfetivo, error) {
	modo := ModoDoLimite(p.AcessoModos, chave)
	usuario := p.Beneficiado()
	if modo == ModoCompat || forcarCompat.Load() || usuario == uuid.Nil {
		return compat, nil
	}
	novo, err := limiteNovo(ctx, q, p, usuario, loja, chave, agora)
	if err != nil {
		if modo == ModoSombra {
			slog.WarnContext(ctx, "acesso: falha ao calcular o limite novo em sombra", "chave", chave, "err", err)
			return compat, nil
		}
		return LimiteEfetivo{}, err
	}
	if modo == ModoSombra {
		restritivo, permissivo := novo.MaisRestritivoQue(compat)
		if restritivo || permissivo {
			// a divergência usa o vocabulário do §25.3: «permitir» é o lado mais permissivo, «negar» o mais restritivo
			modulo, acao := ModuloDe(Acao(chave)), Acao("limite."+chave)
			if restritivo {
				registrarDivergencia(p, modulo, acao, true, false, MotivoSombraMaisRestrita)
			} else {
				registrarDivergencia(p, modulo, acao, false, true, MotivoSombraMaisPermissiva)
			}
		}
		return compat, nil
	}
	return novo, nil
}

func limiteNovo(ctx context.Context, q ConsultaLimites, p authctx.Principal, usuario, loja uuid.UUID, chave string, agora time.Time) (LimiteEfetivo, error) {
	m, err := ResolverLimitesDaPessoa(ctx, q, p.TenantID, usuario, loja, []string{chave}, agora)
	if err != nil {
		return LimiteEfetivo{}, err
	}
	return m[chave], nil
}
