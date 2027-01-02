package plataforma

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/texto"
)

// EMP-04: catálogo de planos da plataforma (limites de usuários e lojas) e dias do teste de uma empresa nova.
// O que a empresa enxerga do próprio plano está em internal/planos.

// PlanoCatalogo é uma linha do catálogo. Limite vazio = sem limite; módulos vazios = todos.
type PlanoCatalogo struct {
	Codigo      string   `json:"codigo"`
	Nome        string   `json:"nome"`
	Descricao   string   `json:"descricao"`
	MaxUsuarios *int     `json:"max_usuarios,omitempty"`
	MaxLojas    *int     `json:"max_lojas,omitempty"`
	Modulos     []string `json:"modulos"`
	Ordem       int      `json:"ordem"`
	Ativo       bool     `json:"ativo"`
	// Condições comerciais (SAAS-01A). Valor ausente = não informado (preço) ou sem limite.
	PrecoMensal           *string   `json:"preco_mensal,omitempty" doc:"Reais por mês, em texto decimal; ausente: não definido"`
	PrecoAnual            *string   `json:"preco_anual,omitempty" doc:"Reais por ano; ausente: não definido"`
	MaxNotasMes           *int      `json:"max_notas_mes,omitempty"`
	MaxMensagensMes       *int      `json:"max_mensagens_mes,omitempty"`
	MaxIABRLMes           *string   `json:"max_ia_brl_mes,omitempty" doc:"Reais de IA por mês"`
	MaxArmazenamentoBytes *int64    `json:"max_armazenamento_bytes,omitempty" doc:"Apenas registrado: ainda não é conferido"`
	Destaque              bool      `json:"destaque"`
	VisivelCadastro       bool      `json:"visivel_cadastro"`
	TodosServicos         bool      `json:"todos_servicos" doc:"Verdadeiro: todos os serviços do catálogo; «modulos» fica vazio"`
	Empresas              int       `json:"empresas" doc:"Empresas que usam atualmente este plano"`
	Contratos             int       `json:"contratos_antigos" doc:"Empresas do plano que mantêm as condições anteriores"`
	Padrao                bool      `json:"padrao" doc:"Plano atribuído aos cadastros novos: não pode ser arquivado nem excluído"`
	Atualizado            time.Time `json:"atualizado_em"`
}

type CatalogoPlanos struct {
	Itens     []PlanoCatalogo `json:"itens"`
	TesteDias int             `json:"teste_dias" doc:"Dias de teste de uma empresa nova"`
	// TesteDiasVersao impede que uma janela antiga grave por cima.
	TesteDiasVersao time.Time `json:"teste_dias_versao" doc:"Versão dos dias de teste; devolva em «versao» ao alterar"`
}

type PlanoEntrada struct {
	Nome        string   `json:"nome" minLength:"2" maxLength:"60"`
	Descricao   string   `json:"descricao,omitempty" required:"false" maxLength:"300"`
	MaxUsuarios *int     `json:"max_usuarios,omitempty" required:"false" minimum:"1" doc:"Vazio: sem limite"`
	MaxLojas    *int     `json:"max_lojas,omitempty" required:"false" minimum:"1" doc:"Vazio: sem limite"`
	Modulos     []string `json:"modulos,omitempty" required:"false" maxItems:"500" doc:"Vazio: todos os módulos"`
	Ordem       int      `json:"ordem,omitempty" required:"false"`
	Ativo       bool     `json:"ativo"`
	// Comercial ausente mantém as condições comerciais como estão; presente, substitui todas (o que não vier fica não informado).
	Comercial *PlanoComercial `json:"comercial,omitempty" required:"false"`
	Aplicar   string          `json:"aplicar,omitempty" required:"false" enum:"novos,todos" doc:"Ao mudar preço, limite ou serviço: «novos» mantém as empresas atuais como estão; «todos» aplica a todas, inclusive às que mantinham condições anteriores. Ausente: redução ou aumento de preço vale como «novos»; o restante alcança quem não mantém condições anteriores"`
	// AceitarReducao e Versao confirmam um «todos» que piora as condições de alguma empresa; Versao vem da prévia.
	AceitarReducao bool       `json:"aceitar_reducao,omitempty" required:"false" doc:"Confirma, com aplicar «todos», a redução de limite ou serviço ou o aumento de preço"`
	Versao         string     `json:"versao,omitempty" required:"false" maxLength:"64" doc:"«versao» devolvida pela prévia; obrigatória com a confirmação"`
	AtualizadoEm   *time.Time `json:"atualizado_em,omitempty" required:"false" doc:"«atualizado_em» do plano lido; 409 se ele mudou ou deixou de existir desde então"`
	Novo           bool       `json:"novo,omitempty" required:"false" doc:"Criação: recusa um código que já existe"`
	Motivo         string     `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

// PlanoComercial são as condições comerciais editáveis do plano.
type PlanoComercial struct {
	PrecoMensal           *string `json:"preco_mensal,omitempty" required:"false" maxLength:"20" doc:"Ex.: «149,90»; ausente: mantém o gravado; texto vazio: retira o preço"`
	PrecoAnual            *string `json:"preco_anual,omitempty" required:"false" maxLength:"20" doc:"Mesma regra do preço mensal"`
	MaxNotasMes           *int    `json:"max_notas_mes,omitempty" required:"false" minimum:"1" maximum:"100000000"`
	MaxMensagensMes       *int    `json:"max_mensagens_mes,omitempty" required:"false" minimum:"1" maximum:"100000000"`
	MaxIABRLMes           *string `json:"max_ia_brl_mes,omitempty" required:"false" maxLength:"20"`
	MaxArmazenamentoBytes *int64  `json:"max_armazenamento_bytes,omitempty" required:"false" minimum:"1"`
	Destaque              bool    `json:"destaque"`
	VisivelCadastro       bool    `json:"visivel_cadastro"`
	TodosServicos         bool    `json:"todos_servicos"`
}

type TesteDiasEntrada struct {
	edicao.Precondicao
	Dias   int    `json:"dias" minimum:"1" maximum:"90"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

var reCodigoPlano = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// planoExiste diz se o código é do catálogo; com soAtivo, só vale plano ativo (usado ao mudar o plano e ao criar empresa).
func planoExiste(ctx context.Context, tx pgx.Tx, codigo string, soAtivo bool) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = $1 AND (ativo OR NOT $2))`, codigo, soAtivo).Scan(&ok)
	return ok, err
}

// codigosPlanos devolve os códigos do catálogo na ordem dele (usado pela margem por plano, CD-11).
func codigosPlanos(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT codigo FROM plataforma_planos ORDER BY ordem, codigo`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Service) Planos(ctx context.Context) (CatalogoPlanos, error) {
	if _, err := s.Dono(ctx); err != nil {
		return CatalogoPlanos{}, err
	}
	out := CatalogoPlanos{Itens: []PlanoCatalogo{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasTermos+`, p.codigo, p.atualizado_em,
			(SELECT count(*)::int FROM app_console_tenants() t WHERE t.plano = p.codigo),
			(SELECT count(*)::int FROM plataforma_contratos c JOIN app_console_tenants() t ON t.id = c.empresa_id AND t.plano = c.plano WHERE c.plano = p.codigo)
			FROM plataforma_planos p ORDER BY p.ordem, p.codigo`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t planoTermos
			var p PlanoCatalogo
			if err := rows.Scan(append(t.destinos(), &p.Codigo, &p.Atualizado, &p.Empresas, &p.Contratos)...); err != nil {
				return err
			}
			t.preencher(&p)
			p.Padrao = p.Codigo == planoPadrao
			out.Itens = append(out.Itens, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if out.TesteDiasVersao, err = versaoConfig(ctx, tx, "teste_dias"); err != nil {
			return err
		}
		out.TesteDias, err = testeDias(ctx, tx)
		return err
	})
	return out, err
}

func testeDias(ctx context.Context, tx pgx.Tx) (int, error) {
	var d int
	err := tx.QueryRow(ctx, `SELECT app_teste_dias()`).Scan(&d)
	return d, err
}

// SalvarPlano cria ou altera um plano do catálogo (com motivo, na auditoria). Arquivar (ativo=false) não muda as empresas que já o usam.
func (s *Service) SalvarPlano(ctx context.Context, codigo string, in PlanoEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if !reCodigoPlano.MatchString(codigo) {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"codigo": msgCodigo})
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if len([]rune(in.Nome)) < 2 {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"nome": "Informe o nome do plano."})
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "modulos", len(in.Modulos), texto.MaxOpcoes, "A lista de módulos") {
		return CatalogoPlanos{}, apperr.Invalid(f)
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		if err := conferirPlano(ctx, tx, codigo, in.AtualizadoEm); err != nil {
			return err
		}
		antes, existia, err := lerTermos(ctx, tx, codigo)
		if err != nil {
			return err
		}
		if in.Novo && existia {
			return apperr.Invalid(map[string]string{"codigo": "Este código já está em uso."})
		}
		depois, err := termosDe(antes, existia, in)
		if err != nil {
			return err
		}
		if err := exigirServicos(depois); err != nil {
			return err
		}
		servicos, err := lerServicos(ctx, tx)
		if err != nil {
			return err
		}
		if err := validarServicosDoPlano(servicos, depois, antes); err != nil {
			return err
		}
		if !existia || !strings.EqualFold(antes.Nome, depois.Nome) {
			if err := nomeLivre(ctx, tx, "plataforma_planos", codigo, depois.Nome); err != nil {
				return err
			}
		}
		if existia && antes.Ativo && !depois.Ativo {
			if err := podeSairDeUso(ctx, tx, codigo); err != nil {
				return err
			}
		}
		var apagados []map[string]any
		if existia && !antes.mesmasCondicoes(depois) {
			switch {
			case in.Aplicar == "todos":
				previa, err := avaliar(ctx, tx, codigo, servicos, antes, depois, false)
				if err != nil {
					return err
				}
				if err := previa.confirmada(in.AceitarReducao, in.Versao); err != nil {
					return err
				}
				if apagados, err = apagarContratos(ctx, tx, codigo, uuid.Nil); err != nil {
					return err
				}
			// quem já contratou mantém o que tem (antes da gravação do plano); quem já mantinha condições anteriores continua com elas
			case in.Aplicar == "novos" || piora(servicos, antes, depois):
				if err := congelarContratos(ctx, tx, codigo); err != nil {
					return err
				}
			}
		}
		if err := gravarTermos(ctx, tx, codigo, depois); err != nil {
			return err
		}
		if err := s.espelharPrecos(ctx, tx); err != nil {
			return err
		}
		if err := exigirPlanoNoCadastro(ctx, tx, msgUltimoPlanoDoCadastro); err != nil {
			return err
		}
		dados := map[string]any{"depois": depois, "aplicar": in.Aplicar, "aceitar_reducao": in.AceitarReducao}
		if existia {
			dados["antes"] = antes
		}
		if len(apagados) > 0 {
			dados["contratos"] = apagados
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "plano.salvar", AlvoTipo: "plano", AlvoNome: codigo, Motivo: in.Motivo, Dados: dados})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	s.planoMudou()
	return s.Planos(ctx)
}

// SalvarTesteDias muda quantos dias de teste uma empresa NOVA recebe (as que já existem não mudam).
func (s *Service) SalvarTesteDias(ctx context.Context, in TesteDiasEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if in.Dias < 1 || in.Dias > 90 {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"dias": "Informe de 1 a 90 dias."})
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		versao, err := versaoConfig(ctx, tx, "teste_dias")
		if err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, versao); err != nil {
			return err
		}
		antes, err := testeDias(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('teste_dias', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, strconv.Itoa(in.Dias)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.teste_dias", AlvoTipo: "config", AlvoNome: "teste_dias", Motivo: in.Motivo, Dados: map[string]any{"antes": antes, "depois": in.Dias}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	return s.Planos(ctx)
}
