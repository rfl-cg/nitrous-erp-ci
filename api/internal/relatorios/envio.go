package relatorios

// O envio agendado roda o relatório salvo com o acesso de hoje de quem recebe. Coluna que o perfil não mostra sai do arquivo e o e-mail
// avisa (Tabela.SemColunas); o mesmo dado num filtro, na ordenação, no agrupamento, numa fórmula ou na tabela dinâmica recusa o envio,
// porque tirar esse uso mudaria o que o relatório diz.

import (
	"context"
	"maps"
	"slices"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// CodigoDadoOculto marca a recusa do envio agendado que depende de um dado escondido do perfil.
const CodigoDadoOculto = "dado_oculto"

const msgTudoOculto = "Nenhuma das colunas salvas está disponível para este perfil de acesso."

// colunaEscondida diz se a coluna existe na origem e o acesso não a mostra (custo sem a permissão ou classe oculta, PERM-17).
func colunaEscondida(d *Def, verCustos bool, campos map[string]string, id string) bool {
	if _, existe := colunaPorID(d.Info.Colunas, id); !existe {
		return false
	}
	_, visivel := colunaPorID(colunasVisiveis(d.Info.Colunas, verCustos, campos), id)
	return !visivel
}

// conferirUso recusa o que a tela também recusaria (filtrar ou ordenar pelo que não se vê, ou só se vê mascarado) e o dado oculto em
// agrupamento, fórmula ou tabela dinâmica (usados).
func conferirUso(d *Def, verCustos bool, campos, filtros map[string]string, sort string, usados []string) error {
	recusa := func(id string) error {
		nome := id
		if c, ok := colunaPorID(d.Info.Colunas, id); ok {
			nome = c.Titulo
		} else if i := slices.IndexFunc(d.Info.Filtros, func(f RelatorioFiltro) bool { return f.ID == id }); i >= 0 {
			nome = d.Info.Filtros[i].Rotulo
		}
		return apperr.ConflictCode(CodigoDadoOculto, "O relatório usa «"+nome+"» num filtro, na ordenação, no agrupamento ou numa fórmula, e esse dado não está disponível para este perfil de acesso.")
	}
	for _, k := range slices.Sorted(maps.Keys(filtros)) {
		if filtros[k] != "" && campos[acesso.ClasseDaColuna(k)] != "" {
			return recusa(k)
		}
	}
	if sort == "" {
		sort = filtros["ordenar_por"]
	}
	if sort != "" && (colunaEscondida(d, verCustos, campos, sort) || campos[acesso.ClasseDaColuna(sort)] != "") {
		return recusa(sort)
	}
	for _, id := range usados {
		if colunaEscondida(d, verCustos, campos, id) {
			return recusa(id)
		}
	}
	return nil
}

// TabelaAgendada é a Tabela do envio agendado de um relatório pronto (regras no topo do arquivo).
func (s *Service) TabelaAgendada(ctx context.Context, id string, p Pedido) (Tabela, error) {
	d, err := s.achar(id)
	if err != nil {
		return Tabela{}, err
	}
	if err := exigir(ctx, d); err != nil {
		return Tabela{}, err
	}
	if d, err = s.comDinamicas(ctx, d); err != nil {
		return Tabela{}, err
	}
	ver, campos := perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos
	if err := conferirUso(d, ver, campos, p.Filtros, p.Sort, nil); err != nil {
		return Tabela{}, err
	}
	cortou := false
	if len(p.Colunas) > 0 {
		mantidas := slices.DeleteFunc(slices.Clone(p.Colunas), func(c string) bool { return colunaEscondida(d, ver, campos, c) })
		if len(mantidas) == 0 { // sem coluna pedida, o motor mandaria as colunas padrão no lugar das escolhidas
			return Tabela{}, apperr.ConflictCode(CodigoDadoOculto, msgTudoOculto)
		}
		cortou, p.Colunas = len(mantidas) < len(p.Colunas), mantidas
	}
	t, err := s.Tabela(ctx, id, p)
	t.SemColunas = cortou
	return t, err
}

// OrdenacaoRecusada diz se o envio do relatório pronto recusaria a ordenação para quem está no contexto (coluna oculta ou mascarada).
func (s *Service) OrdenacaoRecusada(ctx context.Context, id, sort string) (bool, error) {
	d, err := s.achar(id)
	if err != nil {
		return false, nil // o relatório saiu do catálogo
	}
	if d, err = s.comDinamicas(ctx, d); err != nil {
		return false, err
	}
	return conferirUso(d, perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos, nil, sort, nil) != nil, nil
}

// ColunasEscondidas devolve, das colunas pedidas, as que existem no relatório pronto e o acesso de quem está no contexto não mostra.
func (s *Service) ColunasEscondidas(ctx context.Context, id string, colunas []string) ([]string, error) {
	ver, campos := perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos
	if len(colunas) == 0 || (ver && len(campos) == 0) { // nada a esconder
		return nil, nil
	}
	d, err := s.achar(id)
	if err != nil {
		return nil, nil // o relatório saiu do catálogo
	}
	if d, err = s.comDinamicas(ctx, d); err != nil {
		return nil, err
	}
	var out []string
	for _, c := range colunas {
		if colunaEscondida(d, ver, campos, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// conferirReceita é o conferirUso de um relatório personalizado salvo.
func (s *Service) conferirReceita(ctx context.Context, def DefPersonalizado) error {
	src, err := s.fontePermitida(ctx, def.Fonte)
	if err != nil {
		return err
	}
	usados := slices.Clone(def.Agrupar)
	for _, fm := range def.Formulas {
		if f, err := LerFormula(fm.Expressao); err == nil { // fórmula inválida: executar recusa
			usados = append(usados, f.Refs()...)
		}
	}
	if def.Pivot != nil {
		usados = append(usados, def.Pivot.Data, def.Pivot.Medida)
	}
	return conferirUso(src, perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos, def.Filtros, def.OrdenarPor, usados)
}
