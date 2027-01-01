package plataforma

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// SAAS-01A: duplicar, arquivar, reativar e excluir planos, e a prévia de quem é afetado.

type PlanoDuplicarEntrada struct {
	Codigo string `json:"codigo" doc:"Código do plano novo"`
	Nome   string `json:"nome" minLength:"2" maxLength:"60"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type PlanoMotivoEntrada struct {
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" required:"false" doc:"«atualizado_em» do plano lido; 409 se ele mudou ou deixou de existir desde então"`
	Motivo       string     `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

type PlanoExcluirEntrada struct {
	Destino        string     `json:"destino,omitempty" required:"false" doc:"Plano ativo para onde vão as empresas; obrigatório se houver empresas"`
	AceitarReducao bool       `json:"aceitar_reducao,omitempty" required:"false" doc:"Confirma que o destino tem menos limites ou serviços, ou preço maior"`
	Codigo         string     `json:"codigo" minLength:"6" maxLength:"10" doc:"Código do aplicativo autenticador (vale uma vez)"`
	Versao         string     `json:"versao,omitempty" required:"false" maxLength:"64" doc:"«versao» devolvida pela prévia; obrigatória com a confirmação"`
	Motivo         string     `json:"motivo" minLength:"10" maxLength:"300"`
	AtualizadoEm   *time.Time `json:"atualizado_em,omitempty" required:"false" doc:"«atualizado_em» do plano lido; 409 se ele mudou ou deixou de existir desde então"`
}

type PlanoRealinharEntrada struct {
	AceitarReducao bool   `json:"aceitar_reducao,omitempty" required:"false" doc:"Confirma que alguma empresa passa a ter menos limites ou serviços, ou preço diferente"`
	Versao         string `json:"versao,omitempty" required:"false" maxLength:"64" doc:"«versao» devolvida pela prévia com acao «realinhar»; obrigatória com a confirmação"`
	Motivo         string `json:"motivo" minLength:"10" maxLength:"300"`
}

type PlanoPreviaEntrada struct {
	Acao         string          `json:"acao" enum:"salvar,excluir,realinhar"`
	Destino      string          `json:"destino,omitempty" required:"false" doc:"excluir: plano de destino"`
	MaxUsuarios  *int            `json:"max_usuarios,omitempty" required:"false" minimum:"1" doc:"salvar: como na gravação (vazio: sem limite)"`
	MaxLojas     *int            `json:"max_lojas,omitempty" required:"false" minimum:"1"`
	Modulos      []string        `json:"modulos,omitempty" required:"false" maxItems:"500"`
	Comercial    *PlanoComercial `json:"comercial,omitempty" required:"false"`
	AtualizadoEm *time.Time      `json:"atualizado_em,omitempty" required:"false" doc:"«atualizado_em» do plano lido; 409 se ele mudou ou deixou de existir desde então"`
}

type EmpresaAfetada struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Situacao      string    `json:"situacao"`
	Isenta        bool      `json:"isenta" doc:"Empresa sem limites: os limites do plano não valem para ela"`
	Congelada     bool      `json:"congelada" doc:"Mantém as condições anteriores"`
	PerdeLimites  []string  `json:"perde_limites" doc:"usuarios, lojas, notas_mes, mensagens_mes, ia_brl_mes, armazenamento_bytes"`
	PerdeServicos []string  `json:"perde_servicos" doc:"Inclui serviço arquivado que a empresa tinha"`
	PrecoAfetado  bool      `json:"preco_afetado" doc:"O preço mensal ou anual sobe, passa a existir ou é retirado"`
	// preços de antes e de depois, quando o preço muda, inclusive para menos (ausente: sem preço)
	PrecoMensalAntes  *string `json:"preco_mensal_antes,omitempty"`
	PrecoMensalDepois *string `json:"preco_mensal_depois,omitempty"`
	PrecoAnualAntes   *string `json:"preco_anual_antes,omitempty"`
	PrecoAnualDepois  *string `json:"preco_anual_depois,omitempty"`
	// piora ignora a isenção: é o que exige a confirmação
	piora bool
}

type PlanoPrevia struct {
	Empresas   []EmpresaAfetada `json:"empresas" doc:"Empresas que usam o plano"`
	Total      int              `json:"total"`
	ComReducao int              `json:"com_reducao" doc:"Quantas perderiam limite ou serviço, ou passariam a pagar mais"`
	// ExigeConfirmacao considera também quem é isento de limites.
	ExigeConfirmacao bool   `json:"exige_confirmacao" doc:"Verdadeiro: envie aceitar_reducao e versao para excluir ou para gravar com aplicar «todos»"`
	Versao           string `json:"versao" doc:"Identifica o que esta prévia mostrou"`
}

// confirmada recusa uma gravação que piora condições sem a confirmação, ou confirmada sobre uma prévia que já não vale.
func (p PlanoPrevia) confirmada(aceitar bool, versao string) error {
	if versao != "" && versao != p.Versao {
		return apperr.Conflict("A situação mudou desde a prévia: confira as empresas afetadas novamente.")
	}
	if p.ExigeConfirmacao && aceitar && versao == "" {
		return apperr.Conflict("Confira a prévia das empresas afetadas antes de confirmar.")
	}
	if p.ExigeConfirmacao && !aceitar {
		n := 0
		for _, e := range p.Empresas {
			if e.piora {
				n++
			}
		}
		return apperr.Invalid(map[string]string{"aceitar_reducao": "Há " + texto.Plural(n, "empresa", "empresas") + " com menos limite, menos serviço ou mudança de preço: confirme a alteração."})
	}
	return nil
}

func (s *Service) DuplicarPlano(ctx context.Context, origem string, in PlanoDuplicarEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	in.Motivo = exigirMotivo(f, in.Motivo)
	if !reCodigoPlano.MatchString(in.Codigo) {
		f.Add("codigo", msgCodigo)
	}
	if len([]rune(in.Nome)) < 2 {
		f.Add("nome", "Informe o nome do plano.")
	}
	if err := f.Err(); err != nil {
		return CatalogoPlanos{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		t, existe, err := lerTermos(ctx, tx, origem)
		if err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Plano")
		}
		if _, ja, err := lerTermos(ctx, tx, in.Codigo); err != nil {
			return err
		} else if ja {
			return apperr.Invalid(map[string]string{"codigo": "Este código já está em uso."})
		}
		if err := nomeLivre(ctx, tx, "plataforma_planos", in.Codigo, in.Nome); err != nil {
			return err
		}
		t.Nome, t.Ativo, t.Destaque = in.Nome, true, false
		if err := exigirServicos(t); err != nil {
			return err
		}
		if err := gravarTermos(ctx, tx, in.Codigo, t); err != nil {
			return err
		}
		if err := s.espelharPrecos(ctx, tx); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "plano.duplicar", AlvoTipo: "plano", AlvoNome: in.Codigo, Motivo: in.Motivo, Dados: map[string]any{"de": origem, "depois": t}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	s.planoMudou()
	return s.Planos(ctx)
}

// ArquivarPlano tira o plano do cadastro (ativo=false) ou o devolve; quem já usa continua.
func (s *Service) ArquivarPlano(ctx context.Context, codigo string, ativo bool, in PlanoMotivoEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	nome := "plano.arquivar"
	if ativo {
		nome = "plano.reativar"
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		if err := conferirPlano(ctx, tx, codigo, in.AtualizadoEm); err != nil {
			return err
		}
		t, existe, err := lerTermos(ctx, tx, codigo)
		if err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Plano")
		}
		if t.Ativo == ativo {
			if ativo {
				return apperr.Conflict("O plano já está ativo.")
			}
			return apperr.Conflict("O plano já está arquivado.")
		}
		if !ativo {
			if err := podeSairDeUso(ctx, tx, codigo); err != nil {
				return err
			}
		} else {
			reativado := t
			reativado.Ativo = true
			if err := exigirServicos(reativado); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_planos SET ativo = $2, atualizado_em = now() WHERE codigo = $1`, codigo, ativo); err != nil {
			return err
		}
		if err := exigirPlanoNoCadastro(ctx, tx, msgUltimoPlanoDoCadastro); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: nome, AlvoTipo: "plano", AlvoNome: codigo, Motivo: in.Motivo, Dados: map[string]any{"antes": t.Ativo, "depois": ativo}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	s.planoMudou()
	return s.Planos(ctx)
}

// avaliar lista as empresas do plano e o que cada uma perderia ao passar do que vale hoje para «depois»; com «soCongeladas», só as que
// mantêm condições anteriores.
func avaliar(ctx context.Context, tx pgx.Tx, codigo string, servicos []ServicoCatalogo, atual, depois planoTermos, soCongeladas bool) (PlanoPrevia, error) {
	out := PlanoPrevia{Empresas: []EmpresaAfetada{}}
	rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.situacao, i.id IS NOT NULL, c.congelado, c.preco_mensal::text, c.preco_anual::text, c.max_usuarios, c.max_lojas,
		  c.max_notas_mes, c.max_mensagens_mes, c.max_ia_brl_mes::text, c.max_armazenamento_bytes, c.todos_servicos, c.modulos
		FROM app_console_tenants() t
		LEFT JOIN app_console_tenants_isentas() i ON i.id = t.id
		CROSS JOIN LATERAL app_contrato_empresa(t.id) c
		WHERE t.plano = $1 ORDER BY lower(t.nome), t.id`, codigo)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e EmpresaAfetada
		var antes planoTermos
		if err := rows.Scan(&e.ID, &e.Nome, &e.Situacao, &e.Isenta, &e.Congelada, &antes.PrecoMensal, &antes.PrecoAnual, &antes.MaxUsuarios, &antes.MaxLojas,
			&antes.MaxNotasMes, &antes.MaxMensagensMes, &antes.MaxIABRLMes, &antes.MaxArmazenamentoBytes, &antes.TodosServicos, &antes.Modulos); err != nil {
			return out, err
		}
		if soCongeladas && !e.Congelada {
			continue
		}
		e.PerdeLimites, e.PerdeServicos, e.PrecoAfetado = []string{}, servicosPerdidos(servicos, antes, depois), precoAfetado(antes, depois)
		if !e.Isenta {
			e.PerdeLimites = limitesMenores(antes, depois)
		}
		e.piora = piora(servicos, antes, depois)
		if !mesmoValor(antes.PrecoMensal, depois.PrecoMensal) || !mesmoValor(antes.PrecoAnual, depois.PrecoAnual) {
			e.PrecoMensalAntes, e.PrecoMensalDepois = emReais(antes.PrecoMensal), emReais(depois.PrecoMensal)
			e.PrecoAnualAntes, e.PrecoAnualDepois = emReais(antes.PrecoAnual), emReais(depois.PrecoAnual)
		}
		if len(e.PerdeLimites)+len(e.PerdeServicos) > 0 || e.PrecoAfetado {
			out.ComReducao++
		}
		out.ExigeConfirmacao = out.ExigeConfirmacao || e.piora
		out.Empresas = append(out.Empresas, e)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Total = len(out.Empresas)
	// só preço, limites e serviços entram na versão: mudar o nome ou a ordem não invalida a prévia
	condicoes := func(t planoTermos) planoTermos {
		t.Nome, t.Descricao, t.Ordem, t.Ativo, t.Destaque, t.VisivelCadastro = "", "", 0, false, false, false
		t.PrecoMensal, t.PrecoAnual, t.MaxIABRLMes = emReais(t.PrecoMensal), emReais(t.PrecoAnual), emReais(t.MaxIABRLMes)
		t.Modulos = append([]string{}, t.Modulos...)
		slices.Sort(t.Modulos)
		return t
	}
	visto, err := json.Marshal([]any{codigo, condicoes(atual), condicoes(depois), out.Empresas})
	if err != nil {
		return out, err
	}
	out.Versao = hex.EncodeToString(token.Hash(string(visto)))
	return out, nil
}

func menor[T int | int64](antes, depois *T) bool {
	return depois != nil && (antes == nil || *depois < *antes)
}

func limitesMenores(a, d planoTermos) []string {
	out := []string{}
	for _, x := range []struct {
		nome  string
		menor bool
	}{
		{"usuarios", menor(a.MaxUsuarios, d.MaxUsuarios)},
		{"lojas", menor(a.MaxLojas, d.MaxLojas)},
		{"notas_mes", menor(a.MaxNotasMes, d.MaxNotasMes)},
		{"mensagens_mes", menor(a.MaxMensagensMes, d.MaxMensagensMes)},
		{"ia_brl_mes", d.MaxIABRLMes != nil && (a.MaxIABRLMes == nil || num.DecOuZero(*d.MaxIABRLMes).LessThan(num.DecOuZero(*a.MaxIABRLMes)))},
		{"armazenamento_bytes", menor(a.MaxArmazenamentoBytes, d.MaxArmazenamentoBytes)},
	} {
		if x.menor {
			out = append(out, x.nome)
		}
	}
	return out
}

// servicosPerdidos: «todos os serviços» são os ativos mais os que a empresa já tinha, por isso passar para «todos» não perde nenhum. Vindo
// de «todos», a empresa tinha o catálogo inteiro, inclusive o que foi arquivado depois.
func servicosPerdidos(catalogo []ServicoCatalogo, antes, depois planoTermos) []string {
	out := []string{}
	if depois.TodosServicos {
		return out
	}
	for _, s := range catalogo {
		if (antes.TodosServicos || slices.Contains(antes.Modulos, s.Codigo)) && !slices.Contains(depois.Modulos, s.Codigo) {
			out = append(out, s.Codigo)
		}
	}
	return out
}

// PreviaPlano mostra, antes de gravar, quem usa o plano e o que perderia.
func (s *Service) PreviaPlano(ctx context.Context, codigo string, in PlanoPreviaEntrada) (PlanoPrevia, error) {
	if _, err := s.Dono(ctx); err != nil {
		return PlanoPrevia{}, err
	}
	var out PlanoPrevia
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := conferirPlano(ctx, tx, codigo, in.AtualizadoEm); err != nil {
			return err
		}
		antes, existe, err := lerTermos(ctx, tx, codigo)
		if err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Plano")
		}
		depois := antes // realinhar: as condições do catálogo, como estão
		if in.Acao == "excluir" {
			if depois, err = destinoValido(ctx, tx, codigo, in.Destino); err != nil {
				return err
			}
		} else if in.Acao == "salvar" {
			if depois, err = termosDe(antes, true, PlanoEntrada{Nome: antes.Nome, Descricao: antes.Descricao, MaxUsuarios: in.MaxUsuarios, MaxLojas: in.MaxLojas,
				Modulos: in.Modulos, Ordem: antes.Ordem, Ativo: antes.Ativo, Comercial: in.Comercial}); err != nil {
				return err
			}
		}
		servicos, err := lerServicos(ctx, tx)
		if err != nil {
			return err
		}
		out, err = avaliar(ctx, tx, codigo, servicos, antes, depois, in.Acao == "realinhar")
		return err
	})
	if err != nil {
		return PlanoPrevia{}, err
	}
	return out, nil
}

func destinoValido(ctx context.Context, tx pgx.Tx, codigo, destino string) (planoTermos, error) {
	t, existe, err := lerTermos(ctx, tx, destino)
	if err != nil {
		return t, err
	}
	if !existe || !t.Ativo || destino == codigo {
		return t, apperr.Invalid(map[string]string{"destino": "Escolha outro plano ativo para receber as empresas."})
	}
	return t, nil
}

// conferirExclusao é tudo o que pode impedir a exclusão; roda antes de gastar o código do autenticador e de novo na gravação.
// Devolve o plano excluído e as empresas que vão para o destino.
func conferirExclusao(ctx context.Context, tx pgx.Tx, codigo string, in PlanoExcluirEntrada) (planoTermos, []EmpresaAfetada, error) {
	if err := conferirPlano(ctx, tx, codigo, in.AtualizadoEm); err != nil {
		return planoTermos{}, nil, err
	}
	t, existe, err := lerTermos(ctx, tx, codigo)
	if err != nil {
		return t, nil, err
	}
	if !existe {
		return t, nil, apperr.NotFound("Plano")
	}
	if err := podeSairDeUso(ctx, tx, codigo); err != nil {
		return t, nil, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM app_console_tenants() WHERE plano = $1`, codigo).Scan(&n); err != nil {
		return t, nil, err
	}
	if n == 0 {
		return t, nil, nil
	}
	if in.Destino == "" {
		return t, nil, apperr.Invalid(map[string]string{"destino": "Há empresas neste plano: escolha para qual plano elas vão."})
	}
	destino, err := destinoValido(ctx, tx, codigo, in.Destino)
	if err != nil {
		return t, nil, err
	}
	servicos, err := lerServicos(ctx, tx)
	if err != nil {
		return t, nil, err
	}
	previa, err := avaliar(ctx, tx, codigo, servicos, t, destino, false)
	if err != nil {
		return t, nil, err
	}
	return t, previa.Empresas, previa.confirmada(in.AceitarReducao, in.Versao)
}

// ExcluirPlano apaga o plano; as empresas dele vão para o destino sem perder a isenção de limites, a situação nem o teste.
func (s *Service) ExcluirPlano(ctx context.Context, codigo string, in PlanoExcluirEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { _, _, err := conferirExclusao(ctx, tx, codigo, in); return err }); err != nil {
		return CatalogoPlanos{}, err
	}
	if s.identidade == nil {
		return CatalogoPlanos{}, errors.New("console: conferência do autenticador não ligada")
	}
	if err := s.identidade.ProvarCodigoApp(ctx, in.Codigo); err != nil {
		return CatalogoPlanos{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		t, empresas, err := conferirExclusao(ctx, tx, codigo, in)
		if err != nil {
			return err
		}
		ids := num.IDs(empresas, func(e EmpresaAfetada) uuid.UUID { return e.ID })
		rows, err := tx.Query(ctx, `SELECT to_jsonb(c) FROM plataforma_contratos c WHERE c.plano = $1`, codigo)
		if err != nil {
			return err
		}
		contratos, err := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
		if err != nil {
			return err
		}
		for _, e := range empresas {
			var nome, situacao, plano string
			var testeAte any
			// trava a empresa antes de transferir: uma ação do console nela espera
			if err := tx.QueryRow(ctx, `SELECT nome, situacao, plano, teste_ate FROM app_console_tenant_travar($1)`, e.ID).Scan(&nome, &situacao, &plano, &testeAte); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT app_console_tenant_transferir_plano($1, $2)`, e.ID, in.Destino); err != nil {
				return err
			}
			if err := s.auditarTx(ctx, tx, d, Acao{Nome: "empresa.mudar_plano", AlvoTipo: "empresa", EmpresaID: e.ID, AlvoNome: nome, Motivo: in.Motivo,
				Dados: map[string]any{"de": codigo, "para": in.Destino, "por": "plano.excluir"}}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_contratos WHERE plano = $1`, codigo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_planos WHERE codigo = $1`, codigo); err != nil {
			return err
		}
		if err := s.espelharPrecos(ctx, tx); err != nil {
			return err
		}
		if err := exigirPlanoNoCadastro(ctx, tx, msgUltimoPlanoDoCadastro); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "plano.excluir", AlvoTipo: "plano", AlvoNome: codigo, Motivo: in.Motivo,
			Dados: map[string]any{"antes": t, "destino": in.Destino, "empresas": ids, "contratos": contratos}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	s.planoMudou()
	return s.Planos(ctx)
}

// apagarContratos remove as condições anteriores de um plano ou de uma empresa (o outro argumento vai vazio e não casa com nada) e
// devolve o que cada empresa tinha, para a auditoria.
func apagarContratos(ctx context.Context, tx pgx.Tx, codigo string, empresa uuid.UUID) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, `DELETE FROM plataforma_contratos c WHERE c.plano = $1 OR c.empresa_id = $2 RETURNING to_jsonb(c)`, codigo, empresa)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}

// RealinharPlano leva quem mantém condições anteriores às condições atuais do plano. Ninguém muda de plano, então a isenção de limites
// continua; o que cada empresa tinha fica na auditoria.
func (s *Service) RealinharPlano(ctx context.Context, codigo string, in PlanoRealinharEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		t, existe, err := lerTermos(ctx, tx, codigo)
		if err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Plano")
		}
		servicos, err := lerServicos(ctx, tx)
		if err != nil {
			return err
		}
		previa, err := avaliar(ctx, tx, codigo, servicos, t, t, true)
		if err != nil {
			return err
		}
		if err := previa.confirmada(in.AceitarReducao, in.Versao); err != nil {
			return err
		}
		if previa.Total == 0 {
			return apperr.Conflict("Nenhuma empresa mantém condições anteriores neste plano.")
		}
		contratos, err := apagarContratos(ctx, tx, codigo, uuid.Nil)
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "plano.realinhar", AlvoTipo: "plano", AlvoNome: codigo, Motivo: in.Motivo, Dados: map[string]any{
			"depois": t, "aceitar_reducao": in.AceitarReducao, "empresas": num.IDs(previa.Empresas, func(e EmpresaAfetada) uuid.UUID { return e.ID }), "contratos": contratos}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	s.planoMudou()
	return s.Planos(ctx)
}
