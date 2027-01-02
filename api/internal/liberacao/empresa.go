package liberacao

import (
	"context"

	"nitrous/api/internal/platform/perms"
)

// SAAS-03: o que a própria empresa vê. Só o estado dela; com o bloqueio desativado, a resposta é vazia e nada muda na tela.

// ServicoDaEmpresa é um serviço que o bloqueio alcança, e se a empresa o tem.
type ServicoDaEmpresa struct {
	Codigo      string  `json:"codigo"`
	Nome        string  `json:"nome"`
	Descricao   string  `json:"descricao"`
	PrecoMensal *string `json:"preco_mensal,omitempty" doc:"Vazio: preço não definido"`
	Contratado  bool    `json:"contratado" doc:"Falso: a empresa consulta e exporta, mas não cria nem emite neste serviço"`
}

type ServicosDaEmpresa struct {
	Ativo      bool               `json:"ativo" doc:"O bloqueio de serviços está ativado no sistema"`
	Servicos   []ServicoDaEmpresa `json:"servicos"`
	Permissoes map[string]string  `json:"permissoes" doc:"Permissão do catálogo → código do serviço, para marcar as telas de cada um"`
}

// Servicos devolve os serviços da empresa do principal.
func (s *Service) Servicos(ctx context.Context) (ServicosDaEmpresa, error) {
	out := ServicosDaEmpresa{Servicos: []ServicoDaEmpresa{}, Permissoes: map[string]string{}}
	p, err := perms.Principal(ctx)
	if err != nil {
		return out, err
	}
	e, ligado := s.estadoLigado(ctx, p)
	if !ligado {
		return out, nil
	}
	out.Ativo = true
	fora := map[string]bool{}
	for _, f := range s.foraDoPlano(ctx, e) {
		fora[f.Codigo] = true
	}
	for _, c := range e.catalogo {
		if len(doCatalogo.bloqueaveis[c.Codigo]) == 0 {
			continue
		}
		out.Servicos = append(out.Servicos, ServicoDaEmpresa{Codigo: c.Codigo, Nome: c.Nome, Descricao: c.Descricao, PrecoMensal: c.PrecoMensal, Contratado: !fora[c.Codigo]})
		for _, perm := range doCatalogo.todas[c.Codigo] {
			out.Permissoes[perm] = c.Codigo
		}
	}
	return out, nil
}
