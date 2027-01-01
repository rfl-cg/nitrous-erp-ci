package planilha

import (
	"maps"
	"slices"

	"nitrous/api/internal/platform/apperr"
)

// MsgCampoRepetido é a frase de quando duas colunas da planilha apontam para o mesmo campo. Só este pacote a escreve.
const MsgCampoRepetido = "Cada campo pode ser vinculado a apenas uma coluna."

// MsgLigueColuna é a frase de quando falta ligar uma coluna a um campo obrigatório: «Vincule uma coluna ao campo <rótulo>.».
func MsgLigueColuna(rotulo string) string { return "Vincule uma coluna ao campo " + rotulo + "." }

// Obrigatorio é um campo (ou um de vários) que o mapeamento precisa ligar a alguma coluna.
type Obrigatorio struct {
	Qualquer []string // chaves dos campos: basta uma estar ligada
	Rotulo   string   // nome mostrado em «Vincule uma coluna ao campo <rótulo>.»
	Mensagem string   // frase inteira, quando não é a de MsgLigueColuna(Rotulo)
}

// RegrasMapeamento são as conferências de um tipo de planilha. Colunas e Campos nulos pulam a conferência respectiva.
type RegrasMapeamento struct {
	Colunas             map[string]bool           // colunas que a planilha tem
	Campos              map[string]bool           // campos que o tipo de planilha aceita
	Obrigatorios        []Obrigatorio             // conferidos na ordem da lista
	MsgCampoInexistente func(campo string) string // frase do campo que o tipo não tem
}

// LimparMapeamento valida o mapeamento «coluna → campo» que o usuário mandou e devolve o que vale (sem as colunas ignoradas,
// de campo vazio). É o ponto único dessa conferência (importação de pessoas, produtos, lançamentos e migração). As colunas são
// percorridas em ordem alfabética, então com mais de um problema o primeiro erro é sempre o mesmo: coluna fora da planilha,
// campo que não existe, campo repetido e, por último, obrigatório que falta. O erro é 422 no campo «mapeamento».
func LimparMapeamento(mapa map[string]string, r RegrasMapeamento) (map[string]string, error) {
	falha := func(msg string) error { return apperr.Invalid(map[string]string{"mapeamento": msg}) }
	limpo := map[string]string{}
	usados := map[string]bool{}
	for _, col := range slices.Sorted(maps.Keys(mapa)) {
		campo := mapa[col]
		if campo == "" {
			continue
		}
		if r.Colunas != nil && !r.Colunas[col] {
			return nil, falha("A coluna \"" + col + "\" não está na planilha.")
		}
		if r.Campos != nil && !r.Campos[campo] {
			if r.MsgCampoInexistente != nil {
				return nil, falha(r.MsgCampoInexistente(campo))
			}
			return nil, falha("O campo \"" + campo + "\" não existe para este tipo de planilha.")
		}
		if usados[campo] {
			return nil, falha(MsgCampoRepetido)
		}
		usados[campo] = true
		limpo[col] = campo
	}
	for _, o := range r.Obrigatorios {
		if slices.ContainsFunc(o.Qualquer, func(k string) bool { return usados[k] }) {
			continue
		}
		if o.Mensagem != "" {
			return nil, falha(o.Mensagem)
		}
		return nil, falha(MsgLigueColuna(o.Rotulo))
	}
	return limpo, nil
}
