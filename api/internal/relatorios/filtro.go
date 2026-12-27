package relatorios

import (
	"nitrous/api/internal/platform/br"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// conhecido diz se o nome de filtro é um dos que a API aceita: os parâmetros de RelatorioParams (http.go), lista única.
// Cada relatório declara os que valem para ele; os outros dão 422. Relatório novo acrescenta o parâmetro em http.go.
func conhecido(id string) bool {
	_, ok := filtrosDaAPI[id]
	return ok
}

var filtrosDaAPI = RelatorioParams{}.pedido().Filtros

// validarFiltros confere os filtros recebidos contra os que o relatório aceita e o formato de cada um.
// Valor vazio vale como "sem filtro".
func validarFiltros(def *Def, in map[string]string) (map[string]string, error) {
	f := apperr.Fields{}
	out := map[string]string{}
	if def.AceitaLoja && def.LojaPadrao != "" {
		out["loja_id"] = def.LojaPadrao
	}
	aceitos := map[string]RelatorioFiltro{}
	for _, fd := range def.Info.Filtros {
		aceitos[fd.ID] = fd
	}
	if def.AceitaLoja {
		aceitos["loja_id"] = RelatorioFiltro{ID: "loja_id", Tipo: TipoTexto}
	}
	for k, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		fd, ok := aceitos[k]
		if !ok {
			if conhecido(k) {
				f.Add(k, "Este relatório não aceita este filtro.")
			} else {
				f.Add(k, "Filtro desconhecido.")
			}
			continue
		}
		switch fd.Tipo {
		case TipoData:
			br.ParseDataMsg(f, k, v, br.MsgDataFormato)
		case TipoEscolha:
			valido := false
			for _, o := range fd.Opcoes {
				valido = valido || o.Valor == v
			}
			if !valido {
				f.Add(k, "Valor inválido para este filtro.")
			}
		case TipoPessoa:
			if _, err := uuid.Parse(v); err != nil {
				f.Add(k, "Id inválido.")
			}
		}
		if strings.HasSuffix(k, "_id") && !(k == "loja_id" && v == "todas") {
			if _, err := uuid.Parse(v); err != nil {
				f.Add(k, "Id inválido.")
			}
		}
		out[k] = v
	}
	if out["de"] != "" && out["ate"] != "" && out["de"] > out["ate"] {
		f.Add("ate", "A data final não pode ser anterior à inicial.")
	}
	if len(f) > 0 {
		return nil, apperr.Invalid(f)
	}
	return out, nil
}
