package plataforma

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// SAAS-01A: os serviços que um plano inclui. Um serviço novo não bloqueia nada sozinho: só quando o sistema o ligar a uma função.

type ServicoCatalogo struct {
	Codigo      string   `json:"codigo"`
	Nome        string   `json:"nome"`
	Descricao   string   `json:"descricao"`
	PrecoMensal *string  `json:"preco_mensal,omitempty" doc:"Reais por mês como adicional; ausente: não definido"`
	Ordem       int      `json:"ordem"`
	Ativo       bool     `json:"ativo"`
	Depende     []string `json:"depende" doc:"Serviços que precisam estar no mesmo plano"`
	Planos      []string `json:"planos" doc:"Códigos dos planos que o incluem (na listagem)"`
	// AtualizadoEm é a versão que a edição devolve; vem só na leitura.
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty"`
}

type CatalogoServicos struct {
	Itens []ServicoCatalogo `json:"itens"`
}

type ServicoEntrada struct {
	Nome        string   `json:"nome" minLength:"2" maxLength:"60"`
	Descricao   string   `json:"descricao,omitempty" required:"false" maxLength:"300"`
	PrecoMensal *string  `json:"preco_mensal,omitempty" required:"false" maxLength:"20" doc:"Ausente: não definido"`
	Ordem       int      `json:"ordem,omitempty" required:"false"`
	Ativo       bool     `json:"ativo" doc:"Falso arquiva o serviço: os planos que o listam continuam com ele"`
	Depende     []string `json:"depende,omitempty" required:"false" maxItems:"20"`
	Motivo      string   `json:"motivo" minLength:"10" maxLength:"300"`
	// AtualizadoEm e Novo impedem que uma tela antiga desfaça o que outra gravou.
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" required:"false" doc:"«atualizado_em» do serviço lido; 409 se ele mudou desde então"`
	Novo         bool       `json:"novo,omitempty" required:"false" doc:"Criação: recusa um código que já existe"`
}

func lerServicos(ctx context.Context, tx pgx.Tx) ([]ServicoCatalogo, error) {
	rows, err := tx.Query(ctx, `SELECT codigo, nome, descricao, preco_mensal::text, ordem, ativo, depende, atualizado_em FROM plataforma_servicos ORDER BY ordem, codigo`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s ServicoCatalogo, err error) {
		s.Planos = []string{}
		err = r.Scan(&s.Codigo, &s.Nome, &s.Descricao, &s.PrecoMensal, &s.Ordem, &s.Ativo, &s.Depende, &s.AtualizadoEm)
		s.PrecoMensal = emReais(s.PrecoMensal)
		return
	})
}

func servicoDe(catalogo []ServicoCatalogo, codigo string) (ServicoCatalogo, bool) {
	i := slices.IndexFunc(catalogo, func(s ServicoCatalogo) bool { return s.Codigo == codigo })
	if i < 0 {
		return ServicoCatalogo{}, false
	}
	return catalogo[i], true
}

// faltaDependencia devolve a primeira dependência de um serviço incluído que não está na lista.
func faltaDependencia(catalogo []ServicoCatalogo, incluidos []string) (servico, falta ServicoCatalogo, ok bool) {
	for _, c := range incluidos {
		s, existe := servicoDe(catalogo, c)
		if !existe {
			continue
		}
		for _, dep := range s.Depende {
			if !slices.Contains(incluidos, dep) {
				f, _ := servicoDe(catalogo, dep)
				return s, f, true
			}
		}
	}
	return ServicoCatalogo{}, ServicoCatalogo{}, false
}

// validarServicosDoPlano confere só o que mudou: a lista gravada antes continua aceita como está.
func validarServicosDoPlano(catalogo []ServicoCatalogo, depois, antes planoTermos) error {
	if depois.TodosServicos || mesmosCodigos(depois.Modulos, antes.Modulos) && !antes.TodosServicos {
		return nil
	}
	for _, c := range depois.Modulos {
		if slices.Contains(antes.Modulos, c) {
			continue
		}
		if s, ok := servicoDe(catalogo, c); !ok || !s.Ativo {
			return apperr.Invalid(map[string]string{"modulos": "Serviço desconhecido ou arquivado: " + c})
		}
	}
	if s, falta, ok := faltaDependencia(catalogo, depois.Modulos); ok {
		return apperr.Invalid(map[string]string{"modulos": "«" + s.Nome + "» depende de «" + falta.Nome + "»: inclua os dois."})
	}
	return nil
}

// emCiclo diz se algum serviço depende, direta ou indiretamente, de si mesmo.
func emCiclo(catalogo []ServicoCatalogo, de string, visto []string) bool {
	s, _ := servicoDe(catalogo, de)
	for _, d := range s.Depende {
		if slices.Contains(visto, d) || emCiclo(catalogo, d, append(slices.Clone(visto), d)) {
			return true
		}
	}
	return false
}

func (s *Service) Servicos(ctx context.Context) (CatalogoServicos, error) {
	if _, err := s.Dono(ctx); err != nil {
		return CatalogoServicos{}, err
	}
	out := CatalogoServicos{Itens: []ServicoCatalogo{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		itens, err := lerServicos(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT codigo, todos_servicos, modulos FROM plataforma_planos ORDER BY ordem, codigo`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var plano string
			var todos bool
			var modulos []string
			if err := rows.Scan(&plano, &todos, &modulos); err != nil {
				return err
			}
			for i := range itens {
				if todos || slices.Contains(modulos, itens[i].Codigo) {
					itens[i].Planos = append(itens[i].Planos, plano)
				}
			}
		}
		out.Itens = append(out.Itens, itens...)
		return rows.Err()
	})
	return out, err
}

// SalvarServico cria ou altera um serviço do catálogo (com motivo, na auditoria).
func (s *Service) SalvarServico(ctx context.Context, codigo string, in ServicoEntrada) (CatalogoServicos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoServicos{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	in.Motivo = exigirMotivo(f, in.Motivo)
	if !reCodigoPlano.MatchString(codigo) {
		f.Add("codigo", msgCodigo)
	}
	if len([]rune(in.Nome)) < 2 {
		f.Add("nome", "Informe o nome do serviço.")
	}
	preco := valorComercial(f, "preco_mensal", in.PrecoMensal, nil, 1_000_000)
	texto.CabeLista(f, "depende", len(in.Depende), texto.MaxOpcoes, "A lista de dependências")
	if err := f.Err(); err != nil {
		return CatalogoServicos{}, err
	}
	novo := ServicoCatalogo{Codigo: codigo, Nome: in.Nome, Descricao: strings.TrimSpace(in.Descricao), PrecoMensal: preco, Ordem: in.Ordem, Ativo: in.Ativo,
		Depende: num.Unicos(append([]string{}, in.Depende...))}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, in.AtualizadoEm, "Serviço", `SELECT atualizado_em FROM plataforma_servicos WHERE codigo = $1 FOR UPDATE`, codigo); err != nil {
			return err
		}
		catalogo, err := lerServicos(ctx, tx)
		if err != nil {
			return err
		}
		antes, existia := servicoDe(catalogo, codigo)
		if in.Novo && existia {
			return apperr.Invalid(map[string]string{"codigo": "Este código já está em uso."})
		}
		antes.AtualizadoEm = nil
		for _, dep := range novo.Depende {
			x, ok := servicoDe(catalogo, dep)
			if !ok || dep == codigo {
				return apperr.Invalid(map[string]string{"depende": "Escolha outros serviços do catálogo."})
			}
			// dependência nova, ou serviço reativado: não pode apontar para um arquivado
			if novo.Ativo && !x.Ativo && (!antes.Ativo || !slices.Contains(antes.Depende, dep)) {
				return apperr.Invalid(map[string]string{"depende": "«" + x.Nome + "» está arquivado: reative-o antes de depender dele."})
			}
		}
		if !existia || !strings.EqualFold(antes.Nome, novo.Nome) {
			if err := nomeLivre(ctx, tx, "plataforma_servicos", codigo, novo.Nome); err != nil {
				return err
			}
		}
		catalogo = append(slices.DeleteFunc(catalogo, func(x ServicoCatalogo) bool { return x.Codigo == codigo }), novo)
		if emCiclo(catalogo, codigo, []string{codigo}) {
			return apperr.Invalid(map[string]string{"depende": "Um serviço não pode depender de si mesmo, nem por meio de outro."})
		}
		if existia && antes.Ativo && !novo.Ativo && slices.ContainsFunc(catalogo, func(x ServicoCatalogo) bool { return x.Ativo && slices.Contains(x.Depende, codigo) }) {
			return apperr.Conflict("Outro serviço ativo depende deste: altere ou arquive-o primeiro.")
		}
		if !mesmosCodigos(antes.Depende, novo.Depende) {
			// nenhum plano com lista própria pode ficar sem uma dependência nova
			rows, err := tx.Query(ctx, `SELECT nome FROM plataforma_planos WHERE NOT todos_servicos AND $1 = ANY (modulos) AND NOT modulos @> $2::text[] ORDER BY ordem, codigo`, codigo, novo.Depende)
			if err != nil {
				return err
			}
			planos, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			if len(planos) > 0 {
				return apperr.Conflict("Inclua antes a dependência nos planos: " + strings.Join(planos, ", ") + ".")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_servicos (codigo, nome, descricao, preco_mensal, ordem, ativo, depende) VALUES ($1,$2,$3,$4::numeric,$5,$6,$7)
			ON CONFLICT (codigo) DO UPDATE SET nome = EXCLUDED.nome, descricao = EXCLUDED.descricao, preco_mensal = EXCLUDED.preco_mensal, ordem = EXCLUDED.ordem,
			  ativo = EXCLUDED.ativo, depende = EXCLUDED.depende, atualizado_em = now()`,
			codigo, novo.Nome, novo.Descricao, novo.PrecoMensal, novo.Ordem, novo.Ativo, novo.Depende); err != nil {
			return err
		}
		dados := map[string]any{"depois": novo}
		if existia {
			dados["antes"] = antes
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "servico.salvar", AlvoTipo: "servico", AlvoNome: codigo, Motivo: in.Motivo, Dados: dados})
	})
	if err != nil {
		return CatalogoServicos{}, err
	}
	s.planoMudou()
	return s.Servicos(ctx)
}
