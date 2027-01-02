package plataforma

// ---------- Vendas do Nitrous (CD-40) ----------
// Interessados digitados pelo dono, com o estágio da negociação, a indicação e a empresa cliente em que se transformaram (dela sai a
// origem de cada cliente). São dados pessoais: ficam em plataforma_interessados, só o dono lê, e excluir apaga a linha. A auditoria
// guarda o identificador, nunca o nome, o telefone ou o e-mail. Nada é enviado a ninguém.

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

const (
	origemIndicacao = "indicacao"
	msgIDUsado      = "Este identificador já foi usado em outro cadastro. Abra o formulário novamente."
)

// InteressadoDados são os campos que o dono preenche.
type InteressadoDados struct {
	Nome                 string     `json:"nome" minLength:"2" maxLength:"120" doc:"Empresa ou pessoa interessada"`
	Contato              string     `json:"contato,omitempty" maxLength:"120" doc:"Nome de quem responde"`
	Telefone             string     `json:"telefone,omitempty" maxLength:"30"`
	Email                string     `json:"email,omitempty" maxLength:"254"`
	Origem               string     `json:"origem" enum:"indicacao,site,anuncio,evento,contato_direto,outro"`
	IndicadoPorEmpresaID *uuid.UUID `json:"indicado_por_empresa_id,omitempty" doc:"Cliente que indicou (só com origem «indicacao»)"`
	IndicadoPor          string     `json:"indicado_por,omitempty" maxLength:"120" doc:"Quem indicou, quando não é um cliente"`
	Estagio              string     `json:"estagio" enum:"novo,em_contato,proposta,fechado,perdido"`
	ValorProposta        string     `json:"valor_proposta,omitempty" doc:"Reais por mês, em texto decimal"`
	Observacao           string     `json:"observacao,omitempty" maxLength:"1000"`
	ProximoContato       string     `json:"proximo_contato,omitempty" format:"date" doc:"AAAA-MM-DD"`
	EmpresaID            *uuid.UUID `json:"empresa_id,omitempty" doc:"Empresa cliente em que o interessado se transformou"`
}

type InteressadoEntrada struct {
	ID *uuid.UUID `json:"id,omitempty" doc:"Identificador gerado pela tela: repetir o envio não grava duas vezes"`
	InteressadoDados
}

type InteressadoEdicao struct {
	edicao.Precondicao
	InteressadoDados
}

type Interessado struct {
	ID uuid.UUID `json:"id"`
	InteressadoDados
	IndicadoPorNome string    `json:"indicado_por_nome,omitempty" doc:"Nome do cliente que indicou ou o texto informado"`
	EmpresaNome     string    `json:"empresa_nome,omitempty"`
	CriadoEm        time.Time `json:"criado_em"`
	AtualizadoEm    time.Time `json:"atualizado_em"`
}

type ContagemDeInteressados struct {
	Abertos   int `json:"abertos" doc:"Novo, em contato ou com proposta"`
	Proposta  int `json:"proposta"`
	Fechados  int `json:"fechados"`
	Perdidos  int `json:"perdidos"`
	Indicados int `json:"indicados" doc:"Com origem indicação"`
}

type Interessados struct {
	Items    []Interessado          `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PerPage  int                    `json:"per_page"`
	Contagem ContagemDeInteressados `json:"contagem"`
}

type FiltroInteressados struct {
	httpapi.ListParams
	Estagio string `query:"estagio" enum:"abertos,novo,em_contato,proposta,fechado,perdido,todos" default:"abertos"`
}

// OrigemDoCliente é uma empresa cadastrada e de onde ela veio.
type OrigemDoCliente struct {
	EmpresaID     uuid.UUID  `json:"empresa_id"`
	Empresa       string     `json:"empresa"`
	Situacao      string     `json:"situacao"`
	CriadaEm      time.Time  `json:"criada_em"`
	Origem        string     `json:"origem,omitempty" doc:"Vazio: não informada"`
	IndicadoPor   string     `json:"indicado_por,omitempty"`
	Indicacoes    int        `json:"indicacoes" doc:"Interessados que este cliente indicou"`
	InteressadoID *uuid.UUID `json:"interessado_id,omitempty"`
}

const colunasInteressado = `i.id, i.nome, i.contato, i.telefone, i.email, i.origem, i.indicado_por_empresa_id, i.indicado_por, i.estagio,
	coalesce(i.valor_proposta::text, ''), i.observacao, coalesce(to_char(i.proximo_contato, 'YYYY-MM-DD'), ''), i.empresa_id,
	coalesce(ind.nome, i.indicado_por), coalesce(emp.nome, ''), i.criado_em, i.atualizado_em`

const origemInteressado = ` FROM plataforma_interessados i
	LEFT JOIN app_console_tenants() ind ON ind.id = i.indicado_por_empresa_id
	LEFT JOIN app_console_tenants() emp ON emp.id = i.empresa_id`

func lerInteressado(r pgx.Row) (x Interessado, err error) {
	err = r.Scan(&x.ID, &x.Nome, &x.Contato, &x.Telefone, &x.Email, &x.Origem, &x.IndicadoPorEmpresaID, &x.IndicadoPor, &x.Estagio,
		&x.ValorProposta, &x.Observacao, &x.ProximoContato, &x.EmpresaID, &x.IndicadoPorNome, &x.EmpresaNome, &x.CriadoEm, &x.AtualizadoEm)
	return x, err
}

// normalizar apara os campos e confere o que não depende do banco.
func (in *InteressadoDados) normalizar() error {
	f := apperr.Fields{}
	for _, c := range []*string{&in.Nome, &in.Contato, &in.Telefone, &in.Email, &in.IndicadoPor, &in.Observacao, &in.ValorProposta} {
		*c = trim(*c)
	}
	if utf8.RuneCountInString(in.Nome) < 2 {
		f.Add("nome", "Informe o nome do interessado.")
	}
	f.SemControle("nome", in.Nome, "contato", in.Contato, "telefone", in.Telefone, "indicado_por", in.IndicadoPor)
	if in.Email != "" {
		in.Email = strings.ToLower(in.Email)
		if !texto.EmailValido(in.Email) {
			f.Add("email", "E-mail inválido.")
		}
	}
	if in.ValorProposta != "" {
		v, ok := num.Texto(in.ValorProposta)
		if !ok || v.IsNegative() || v.Exponent() < -2 || v.Cmp(num.TextoOuZero("9999999999.99")) > 0 {
			f.Add("valor_proposta", "Informe um valor em reais, com até duas casas.")
		} else {
			in.ValorProposta = num.S2(v)
		}
	}
	if in.ProximoContato != "" {
		if _, ok := br.DataISO(in.ProximoContato); !ok {
			f.Add("proximo_contato", "Informe uma data válida.")
		}
	}
	if in.Origem != origemIndicacao {
		in.IndicadoPor, in.IndicadoPorEmpresaID = "", nil
	}
	if in.IndicadoPorEmpresaID != nil {
		in.IndicadoPor = ""
		if in.EmpresaID != nil && *in.EmpresaID == *in.IndicadoPorEmpresaID {
			f.Add("indicado_por_empresa_id", "A empresa não pode indicar a si mesma.")
		}
	}
	return f.Err()
}

// conferirEmpresas confere, na transação da gravação, as empresas citadas.
func conferirEmpresas(ctx context.Context, tx pgx.Tx, in InteressadoDados, id uuid.UUID) error {
	f := apperr.Fields{}
	for _, c := range []struct {
		campo   string
		empresa *uuid.UUID
	}{{"indicado_por_empresa_id", in.IndicadoPorEmpresaID}, {"empresa_id", in.EmpresaID}} {
		campo, empresa := c.campo, c.empresa
		if empresa == nil {
			continue
		}
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_console_tenants() WHERE id = $1)`, *empresa).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			f.Add(campo, "Empresa não encontrada.")
		}
	}
	if in.EmpresaID != nil {
		var outro bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_interessados WHERE empresa_id = $1 AND id <> $2)`, *in.EmpresaID, id).Scan(&outro); err != nil {
			return err
		}
		if outro {
			f.Add("empresa_id", "Esta empresa já está ligada a outro cadastro.")
		}
	}
	return f.Err()
}

func argsDoInteressado(in InteressadoDados) []any {
	return []any{in.Nome, in.Contato, in.Telefone, in.Email, in.Origem, in.IndicadoPorEmpresaID, in.IndicadoPor, in.Estagio,
		in.ValorProposta, in.Observacao, in.ProximoContato, in.EmpresaID}
}

// Interessados lista pelo próximo contato e, sem ele, pelo mais recente.
func (s *Service) Interessados(ctx context.Context, f FiltroInteressados) (Interessados, error) {
	j := db.NovaJanela(f.Page, f.PerPage, 25, 0)
	out := Interessados{Items: []Interessado{}, Page: j.Page, PerPage: j.Per}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	estagio := f.Estagio
	if estagio == "" {
		estagio = "abertos"
	}
	onde := ` WHERE ($1 = 'todos' OR ($1 = 'abertos' AND i.estagio IN ('novo', 'em_contato', 'proposta')) OR i.estagio = $1)
		AND ($2 = '%%' OR ` + busca.SemAcento("i.nome || ' ' || i.contato || ' ' || i.email || ' ' || i.telefone") + ` LIKE $2)`
	q := busca.Contem(busca.Norm(trim(f.Q)))
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE estagio IN ('novo', 'em_contato', 'proposta'))::int,
				count(*) FILTER (WHERE estagio = 'proposta')::int, count(*) FILTER (WHERE estagio = 'fechado')::int,
				count(*) FILTER (WHERE estagio = 'perdido')::int, count(*) FILTER (WHERE origem = 'indicacao')::int FROM plataforma_interessados`).
			Scan(&out.Contagem.Abertos, &out.Contagem.Proposta, &out.Contagem.Fechados, &out.Contagem.Perdidos, &out.Contagem.Indicados); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_interessados i`+onde, estagio, q).Scan(&out.Total); err != nil { // x:ok sql: partes constantes
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasInteressado+origemInteressado+onde+ // x:ok sql: partes constantes
			` ORDER BY i.proximo_contato NULLS LAST, i.criado_em DESC, i.id DESC`+j.SQL(), estagio, q)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Interessado, error) { return lerInteressado(r) })
		return err
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "interessados")
	}
	return out, err
}

func (s *Service) buscarInteressado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Interessado, error) {
	x, err := lerInteressado(tx.QueryRow(ctx, `SELECT `+colunasInteressado+origemInteressado+` WHERE i.id = $1`, id)) // x:ok sql: partes constantes
	if errors.Is(err, pgx.ErrNoRows) {
		return x, naoEncontrado()
	}
	return x, err
}

// Interessado devolve um cadastro (a tela de origem dos clientes abre por ele).
func (s *Service) Interessado(ctx context.Context, id uuid.UUID) (out Interessado, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		out, err = s.buscarInteressado(ctx, tx, id)
		return err
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "interessados")
	}
	return out, err
}

// CriarInteressado grava um interessado. Reenviar o mesmo identificador com o mesmo conteúdo devolve o que já foi gravado.
func (s *Service) CriarInteressado(ctx context.Context, in InteressadoEntrada) (out Interessado, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	if err := in.normalizar(); err != nil {
		return out, err
	}
	id := uuid.Must(uuid.NewV7())
	if in.ID != nil && *in.ID != uuid.Nil {
		id = *in.ID
	}
	agora := s.Now()
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		atual, err := s.buscarInteressado(ctx, tx, id)
		if err == nil {
			if !mesmosDados(atual.InteressadoDados, in.InteressadoDados) {
				return apperr.Conflict(msgIDUsado)
			}
			out = atual
			return nil
		}
		if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindNotFound {
			return err
		}
		if err := conferirEmpresas(ctx, tx, in.InteressadoDados, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_interessados (id, nome, contato, telefone, email, origem, indicado_por_empresa_id,
				indicado_por, estagio, valor_proposta, observacao, proximo_contato, empresa_id, criado_em, atualizado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::numeric,$11,NULLIF($12,'')::date,$13,$14,$14) ON CONFLICT (id) DO NOTHING`,
			append(append([]any{id}, argsDoInteressado(in.InteressadoDados)...), agora)...)
		if err != nil {
			return db.UnicaEmCampo(err, "empresa_id", "Esta empresa já está ligada a outro cadastro.", "plataforma_interessados_empresa_id_key")
		}
		if tag.RowsAffected() == 0 { // o mesmo envio chegou duas vezes ao mesmo tempo
			out, err = s.buscarInteressado(ctx, tx, id)
			return err
		}
		if err := s.auditarInteressado(ctx, tx, d, "cliente.interessado_criado", id, in.InteressadoDados, "Cadastro de interessado"); err != nil {
			return err
		}
		out, err = s.buscarInteressado(ctx, tx, id)
		return err
	})
	return out, err
}

// mesmosDados compara o que a tela enviou com o que está gravado (ponteiros pelo valor).
func mesmosDados(a, b InteressadoDados) bool {
	mesmo := func(x, y *uuid.UUID) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	if !mesmo(a.IndicadoPorEmpresaID, b.IndicadoPorEmpresaID) || !mesmo(a.EmpresaID, b.EmpresaID) {
		return false
	}
	a.IndicadoPorEmpresaID, a.EmpresaID, b.IndicadoPorEmpresaID, b.EmpresaID = nil, nil, nil, nil
	return a == b
}

func (s *Service) auditarInteressado(ctx context.Context, tx pgx.Tx, d Dono, acao string, id uuid.UUID, in InteressadoDados, motivo string) error {
	a := Acao{Nome: acao, AlvoTipo: "interessado", AlvoNome: id.String(), Motivo: motivo, Dados: map[string]any{"estagio": in.Estagio, "origem": in.Origem}}
	if in.EmpresaID != nil {
		a.EmpresaID = *in.EmpresaID
	}
	return s.auditarTx(ctx, tx, d, a)
}

// SalvarInteressado altera o cadastro (estágio incluído), recusando uma tela desatualizada.
func (s *Service) SalvarInteressado(ctx context.Context, id uuid.UUID, in InteressadoEdicao) (out Interessado, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	if err := in.normalizar(); err != nil {
		return out, err
	}
	agora := s.Now()
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Interessado", `SELECT atualizado_em FROM plataforma_interessados WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		if err := conferirEmpresas(ctx, tx, in.InteressadoDados, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE plataforma_interessados SET nome=$2, contato=$3, telefone=$4, email=$5, origem=$6, indicado_por_empresa_id=$7,
				indicado_por=$8, estagio=$9, valor_proposta=NULLIF($10,'')::numeric, observacao=$11, proximo_contato=NULLIF($12,'')::date, empresa_id=$13,
				atualizado_em=greatest($14::timestamptz, atualizado_em + interval '1 microsecond') WHERE id=$1`,
			append(append([]any{id}, argsDoInteressado(in.InteressadoDados)...), agora)...)
		if err != nil {
			return db.UnicaEmCampo(err, "empresa_id", "Esta empresa já está ligada a outro cadastro.", "plataforma_interessados_empresa_id_key")
		}
		if tag.RowsAffected() == 0 {
			return naoEncontrado()
		}
		if err := s.auditarInteressado(ctx, tx, d, "cliente.interessado_alterado", id, in.InteressadoDados, "Alteração de interessado"); err != nil {
			return err
		}
		out, err = s.buscarInteressado(ctx, tx, id)
		return err
	})
	return out, err
}

// motivosDeExclusao são fixos: a auditoria não é apagada, e um texto livre poderia levar nome ou telefone para ela.
var motivosDeExclusao = map[string]string{
	"pedido_do_interessado": "Pedido do interessado",
	"cadastro_duplicado":    "Cadastro duplicado",
	"cadastro_indevido":     "Cadastro feito por engano",
}

// ExcluirInteressado apaga o cadastro e os dados pessoais dele.
func (s *Service) ExcluirInteressado(ctx context.Context, id uuid.UUID, motivo string) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, ok := motivosDeExclusao[motivo]
	if !ok {
		return apperr.Invalid(map[string]string{"motivo": "Selecione o motivo da exclusão."})
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM plataforma_interessados WHERE id = $1`, id)
		if err != nil || tag.RowsAffected() == 0 {
			if err == nil {
				err = naoEncontrado()
			}
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cliente.interessado_excluido", AlvoTipo: "interessado", AlvoNome: id.String(), Motivo: motivo})
	})
}

// OrigemDosClientes lista as empresas cadastradas, da mais recente para a mais antiga, com a origem de cada uma.
func (s *Service) OrigemDosClientes(ctx context.Context, p httpapi.ListParams) (httpapi.Page[OrigemDoCliente], error) {
	j := db.NovaJanela(p.Page, p.PerPage, 25, 0)
	out := httpapi.Page[OrigemDoCliente]{Items: []OrigemDoCliente{}, Page: j.Page, PerPage: j.Per}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	q := busca.Contem(busca.Norm(trim(p.Q)))
	onde := ` FROM app_console_tenants() t WHERE $1 = '%%' OR ` + busca.SemAcento("t.nome") + ` LIKE $1`
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int`+onde, q).Scan(&out.Total); err != nil { // x:ok sql: partes constantes
			return err
		}
		rows, err := tx.Query(ctx, `WITH t AS (SELECT t.id, t.nome, t.situacao, t.created_at`+onde+` ORDER BY t.created_at DESC, t.id DESC`+j.SQL()+`)
			SELECT t.id, t.nome, t.situacao, t.created_at, coalesce(i.origem, ''), coalesce(ind.nome, i.indicado_por, ''),
				(SELECT count(*)::int FROM plataforma_interessados x WHERE x.indicado_por_empresa_id = t.id), i.id
			FROM t LEFT JOIN plataforma_interessados i ON i.empresa_id = t.id
				LEFT JOIN app_console_tenants() ind ON ind.id = i.indicado_por_empresa_id
			ORDER BY t.created_at DESC, t.id DESC`, q) // x:ok sql: partes constantes
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x OrigemDoCliente, err error) {
			return x, r.Scan(&x.EmpresaID, &x.Empresa, &x.Situacao, &x.CriadaEm, &x.Origem, &x.IndicadoPor, &x.Indicacoes, &x.InteressadoID)
		})
		return err
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "origens")
	}
	return out, err
}

// ---------- cadastro público ----------

const chaveCadastroPublico = "cadastro_publico" // plataforma_config: só «0» fecha

// CadastroPublico é o estado do cadastro de empresa nova.
type CadastroPublico struct {
	Aberto      bool `json:"aberto" doc:"O cadastro aceita empresa nova agora"`
	Servidor    bool `json:"servidor_permite" doc:"false: a configuração do servidor (NITROUS_CADASTRO_ABERTO) mantém o cadastro fechado"`
	ChaveDoDono bool `json:"chave_do_console" doc:"false: o dono fechou o cadastro pelo console"`
}

type CadastroPublicoEntrada struct {
	Aberto bool   `json:"aberto"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório: vai para o registro de auditoria do console"`
}

func (s *Service) lerCadastroPublico(ctx context.Context, tx pgx.Tx) (c CadastroPublico, err error) {
	c.Servidor = !s.cadastroFechadoPeloServidor
	err = tx.QueryRow(ctx, `SELECT app_cadastro_publico()`).Scan(&c.ChaveDoDono)
	c.Aberto = c.Servidor && c.ChaveDoDono
	return c, err
}

// ComCadastroFechadoPeloServidor informa o teto do ambiente, que o console não ultrapassa.
func (s *Service) ComCadastroFechadoPeloServidor(fechado bool) *Service {
	s.cadastroFechadoPeloServidor = fechado
	return s
}

// CadastroPublico devolve o estado do cadastro público.
func (s *Service) CadastroPublico(ctx context.Context) (c CadastroPublico, err error) {
	if _, err := s.Dono(ctx); err != nil {
		return c, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		c, err = s.lerCadastroPublico(ctx, tx)
		return err
	})
	return c, err
}

// SalvarCadastroPublico abre ou fecha o cadastro pela chave do console. Abrir não vale contra o ambiente.
func (s *Service) SalvarCadastroPublico(ctx context.Context, in CadastroPublicoEntrada) (c CadastroPublico, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return c, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return c, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := s.lerCadastroPublico(ctx, tx)
		if err != nil {
			return err
		}
		valor := "0"
		if in.Aberto {
			valor = "1"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chaveCadastroPublico, valor); err != nil {
			return err
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: "config.cadastro_publico", AlvoTipo: "config", AlvoNome: chaveCadastroPublico, Motivo: in.Motivo,
			Dados: map[string]any{"antes": antes.ChaveDoDono, "depois": in.Aberto}}); err != nil {
			return err
		}
		c, err = s.lerCadastroPublico(ctx, tx)
		return err
	})
	return c, err
}
