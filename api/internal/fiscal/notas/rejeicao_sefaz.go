package notas

import (
	"context"

	"nitrous/api/internal/fiscal/rejeicoes"
	"nitrous/api/internal/platform/perms"
)

// RejeicaoSefaz é a explicação de um cStat de rejeição, do catálogo oficial (fiscal/rejeicoes, MOC 7.0 Anexo I).
// A mensagem original da SEFAZ não é substituída: ela continua no motivo da nota.
type RejeicaoSefaz struct {
	CStat    int    `json:"cstat" doc:"Código de retorno da SEFAZ"`
	Causa    string `json:"causa" doc:"O que a SEFAZ apontou, em português"`
	Correcao string `json:"correcao" doc:"O que ajustar no Nitrous (tela e campo)"`
	Repetir  string `json:"repetir" enum:"nao,consultar,sim" doc:"É possível tentar novamente sem alterar nada? nao: corrija antes; consultar: consulte a situação na SEFAZ antes de emitir novamente; sim: a causa é temporária"`
	Fonte    string `json:"fonte" doc:"Seção e regra do MOC (ou NT) de origem da explicação"`
	Campo    string `json:"campo,omitempty" required:"false" doc:"Campo da nota que a rejeição aponta, no mesmo caminho dos erros de validação («itens[].» = no item recusado). Ausente quando a correção não está num único campo da nota"`
}

// ResultadoRejeicaoSefaz é a resposta de «explicar rejeição»: um código fora do catálogo volta com conhecida=false e sem explicação.
type ResultadoRejeicaoSefaz struct {
	CStat      int            `json:"cstat"`
	Conhecida  bool           `json:"conhecida" doc:"O código está no catálogo de rejeições mais comuns"`
	Explicacao *RejeicaoSefaz `json:"explicacao,omitempty" required:"false"`
}

// explicacaoRejeicao devolve a explicação do catálogo, ou nil quando o código não consta (a tela mostra só o texto original).
func explicacaoRejeicao(cstat int) *RejeicaoSefaz {
	r, ok := rejeicoes.Buscar(cstat)
	if !ok {
		return nil
	}
	return &RejeicaoSefaz{CStat: r.CStat, Causa: r.Causa, Correcao: r.Correcao, Repetir: r.Repetir, Fonte: r.Fonte, Campo: rejeicoes.Campo(cstat)}
}

// ExplicarRejeicao explica um cStat de rejeição da NF-e/NFC-e. Só leitura do catálogo; não toca o banco.
func (s *Service) ExplicarRejeicao(ctx context.Context, cstat int) (ResultadoRejeicaoSefaz, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar"); err != nil {
		return ResultadoRejeicaoSefaz{}, err
	}
	e := explicacaoRejeicao(cstat)
	return ResultadoRejeicaoSefaz{CStat: cstat, Conhecida: e != nil, Explicacao: e}, nil
}
