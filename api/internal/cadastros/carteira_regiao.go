package cadastros

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/perms"
)

// CRM-G02 (carteira e territórios): regiões por cidade, bairro ou faixa de CEP, cada uma com o vendedor da região. O dono do cliente
// continua em pessoas.vendedor_id; a região só diz quem recebe o cliente novo e serve de filtro para «Transferir carteira».

// Permissões da carteira. «ver» lê regiões, a fila «sem vendedor» e o histórico; «editar» cuida das regiões; «transferir» move a carteira
// (leva oportunidades abertas e a parte da meta; a comissão dos pedidos feitos fica com quem vendeu). O escopo por vendedor é do PERM-05.
const (
	PermCarteiraVer        = "cadastros.carteira.ver"
	PermCarteiraEditar     = "cadastros.carteira.editar"
	PermCarteiraTransferir = "cadastros.carteira.transferir"
)

// Tipos de região, do mais específico ao mais geral: o bairro vence a faixa de CEP, que vence a cidade.
const (
	RegiaoBairro = "bairro"
	RegiaoCEP    = "cep"
	RegiaoCidade = "cidade"
)

// RegiaoCarteiraEntrada é o que se grava de uma região. Cidade e UF valem para «cidade» e «bairro»; a faixa de CEP (8 dígitos) só para «cep».
type RegiaoCarteiraEntrada struct {
	Nome         string     `json:"nome" minLength:"1" maxLength:"80" doc:"Nome da região (único na empresa)"`
	Tipo         string     `json:"tipo" enum:"cidade,bairro,cep" doc:"cidade (cidade + UF), bairro (bairro + cidade + UF) ou cep (faixa de CEP). Vale a mais específica: bairro, depois faixa de CEP, depois cidade"`
	UF           string     `json:"uf,omitempty" required:"false" doc:"Sigla do estado (cidade e bairro)"`
	Cidade       string     `json:"cidade,omitempty" required:"false" maxLength:"80" doc:"Cidade (tipos cidade e bairro); sem diferença de acento ou caixa"`
	Bairro       string     `json:"bairro,omitempty" required:"false" maxLength:"80" doc:"Bairro (tipo bairro)"`
	CEPInicio    string     `json:"cep_inicio,omitempty" required:"false" doc:"Primeiro CEP da faixa, com ou sem hífen (tipo cep)"`
	CEPFim       string     `json:"cep_fim,omitempty" required:"false" doc:"Último CEP da faixa, com ou sem hífen (tipo cep)"`
	VendedorID   uuid.UUID  `json:"vendedor_id" doc:"Funcionário que recebe os clientes novos da região"`
	SupervisorID *uuid.UUID `json:"supervisor_id,omitempty" required:"false" doc:"Funcionário supervisor da região (só informa)"`
	Ordem        int        `json:"ordem,omitempty" required:"false" minimum:"0" maximum:"32000" doc:"Desempate entre regiões do mesmo tipo que cobrem o mesmo endereço: menor primeiro"`
	Ativa        *bool      `json:"ativa,omitempty" required:"false" doc:"Região inativa não recebe cliente novo (padrão: ativa)"`
}

// RegiaoCarteira é a região como a lista devolve.
type RegiaoCarteira struct {
	RegiaoCarteiraEntrada
	ID             uuid.UUID `json:"id"`
	VendedorNome   string    `json:"vendedor_nome"`
	SupervisorNome string    `json:"supervisor_nome,omitempty"`
	CriadaEm       time.Time `json:"criada_em"`
}

func (r RegiaoCarteira) ativa() bool { return r.Ativa == nil || *r.Ativa }

// pontosRegiao é a especificidade do tipo (quanto maior, mais específica).
func pontosRegiao(tipo string) int {
	switch tipo {
	case RegiaoBairro:
		return 3
	case RegiaoCEP:
		return 2
	case RegiaoCidade:
		return 1
	}
	return 0
}

// casa diz se o endereço pertence à região. Cidade e bairro comparam sem acento e sem caixa; o UF é obrigatório nos dois lados.
func (r RegiaoCarteira) casa(e endereco.Endereco) bool {
	switch r.Tipo {
	case RegiaoCEP:
		cep := br.Digits(e.CEP)
		return len(cep) == 8 && cep >= r.CEPInicio && cep <= r.CEPFim
	case RegiaoCidade, RegiaoBairro:
		if !strings.EqualFold(strings.TrimSpace(e.UF), r.UF) || busca.Norm(e.Cidade) != busca.Norm(r.Cidade) {
			return false
		}
		return r.Tipo == RegiaoCidade || busca.Norm(e.Bairro) == busca.Norm(r.Bairro)
	}
	return false
}

// larguraCEP é o tamanho da faixa (a mais estreita vence entre duas faixas que cobrem o mesmo CEP).
func (r RegiaoCarteira) larguraCEP() int {
	if r.Tipo != RegiaoCEP {
		return 0
	}
	return cepNumero(r.CEPFim) - cepNumero(r.CEPInicio)
}

func cepNumero(cep string) int {
	if n, err := strconv.Atoi(br.Digits(cep)); err == nil {
		return n
	}
	return 0
}

// CasarRegiao devolve a região mais específica que cobre o endereço, ou nil. Regra: bairro > faixa de CEP > cidade; entre faixas de CEP,
// a mais estreita; empatando, a de menor «ordem», depois o nome e o id (resultado sempre o mesmo). Região inativa não entra.
func CasarRegiao(regioes []RegiaoCarteira, e endereco.Endereco) *RegiaoCarteira {
	var melhor *RegiaoCarteira
	for i := range regioes {
		r := &regioes[i]
		if !r.ativa() || !r.casa(e) {
			continue
		}
		if melhor == nil || regiaoMelhor(*r, *melhor) {
			melhor = r
		}
	}
	return melhor
}

func regiaoMelhor(a, b RegiaoCarteira) bool {
	if pa, pb := pontosRegiao(a.Tipo), pontosRegiao(b.Tipo); pa != pb {
		return pa > pb
	}
	if la, lb := a.larguraCEP(), b.larguraCEP(); la != lb {
		return la < lb
	}
	if a.Ordem != b.Ordem {
		return a.Ordem < b.Ordem
	}
	if a.Nome != b.Nome {
		return a.Nome < b.Nome
	}
	return a.ID.String() < b.ID.String()
}

// normalizarRegiao confere e padroniza a entrada (UF em maiúsculas, CEP só com dígitos) e zera o que o tipo não usa.
func normalizarRegiao(in *RegiaoCarteiraEntrada) error {
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da região.")
	}
	in.UF, in.Cidade, in.Bairro = strings.ToUpper(strings.TrimSpace(in.UF)), strings.TrimSpace(in.Cidade), strings.TrimSpace(in.Bairro)
	switch in.Tipo {
	case RegiaoCidade, RegiaoBairro:
		if len(in.UF) != 2 {
			f.Add("uf", "Informe a sigla do estado (2 letras).")
		}
		if in.Cidade == "" {
			f.Add("cidade", "Informe a cidade.")
		}
		if in.Tipo == RegiaoBairro && in.Bairro == "" {
			f.Add("bairro", "Informe o bairro.")
		}
		if in.Tipo == RegiaoCidade {
			in.Bairro = ""
		}
		in.CEPInicio, in.CEPFim = "", ""
	case RegiaoCEP:
		in.CEPInicio, in.CEPFim = br.Digits(in.CEPInicio), br.Digits(in.CEPFim)
		if len(in.CEPInicio) != 8 {
			f.Add("cep_inicio", "Informe o primeiro CEP da faixa (8 dígitos).")
		}
		if len(in.CEPFim) != 8 {
			f.Add("cep_fim", "Informe o último CEP da faixa (8 dígitos).")
		}
		if len(in.CEPInicio) == 8 && len(in.CEPFim) == 8 && in.CEPInicio > in.CEPFim {
			f.Add("cep_fim", "O último CEP não pode ser menor que o primeiro.")
		}
		in.UF, in.Cidade, in.Bairro = "", "", ""
	default:
		f.Add("tipo", "Use cidade, bairro ou cep.")
	}
	return f.Err()
}

// confereFuncionariosAtivos confere que os ids são de funcionários ativos da empresa (vendedor e supervisor da região, destino da transferência).
func confereFuncionariosAtivos(ctx context.Context, tx pgx.Tx, campo string, ids ...uuid.UUID) error {
	for _, id := range ids {
		var ativo bool
		achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT ativo FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, id), &ativo)
		if err != nil {
			return err
		}
		if !achou || !ativo {
			return apperr.Invalid(map[string]string{campo: "Selecione um funcionário ativo da empresa."})
		}
	}
	return nil
}

const sqlRegioes = `SELECT r.id, r.nome, r.tipo, coalesce(r.uf,''), coalesce(r.cidade,''), coalesce(r.bairro,''), coalesce(r.cep_inicio,''), coalesce(r.cep_fim,''),
	r.vendedor_id, r.supervisor_id, r.ordem, r.ativa, r.created_at, coalesce(v.nome,''), coalesce(sv.nome,'')
	FROM carteira_regioes r JOIN funcionarios v ON v.id = r.vendedor_id LEFT JOIN funcionarios sv ON sv.id = r.supervisor_id`

func lerRegioes(rows pgx.Rows) ([]RegiaoCarteira, error) {
	defer rows.Close()
	out := []RegiaoCarteira{}
	for rows.Next() {
		var r RegiaoCarteira
		var ordem int16
		var ativa bool
		if err := rows.Scan(&r.ID, &r.Nome, &r.Tipo, &r.UF, &r.Cidade, &r.Bairro, &r.CEPInicio, &r.CEPFim, &r.VendedorID, &r.SupervisorID, &ordem, &ativa, &r.CriadaEm,
			&r.VendedorNome, &r.SupervisorNome); err != nil {
			return nil, err
		}
		r.Ordem, r.Ativa = int(ordem), &ativa
		out = append(out, r)
	}
	return out, rows.Err()
}

// regioesTx lê todas as regiões da empresa (poucas: uma por cidade, bairro ou faixa).
func regioesTx(ctx context.Context, tx pgx.Tx) ([]RegiaoCarteira, error) {
	rows, err := tx.Query(ctx, sqlRegioes+` ORDER BY r.ordem, r.nome, r.id`)
	if err != nil {
		return nil, err
	}
	return lerRegioes(rows)
}

// VendedorDaRegiao devolve o vendedor da região mais específica que cobre o endereço (nil quando nenhuma cobre). É o ponto único da
// atribuição por território: o cliente novo (criarTx) usa, e a captação de leads (CRM-G10) usa a mesma regra.
func VendedorDaRegiao(ctx context.Context, tx pgx.Tx, e endereco.Endereco) (*uuid.UUID, error) {
	regioes, err := regioesTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	if r := CasarRegiao(regioes, e); r != nil {
		return &r.VendedorID, nil
	}
	return nil, nil
}

// vendedorDoEnderecoNovo: o vendedor da região para o cliente que está sendo criado sem vendedor (endereço principal ou, sem marca, o primeiro).
func vendedorDoEnderecoNovo(ctx context.Context, tx pgx.Tx, enderecos []Endereco) (*uuid.UUID, error) {
	if len(enderecos) == 0 {
		return nil, nil
	}
	e := enderecos[0]
	for _, c := range enderecos {
		if c.Principal {
			e = c
			break
		}
	}
	return VendedorDaRegiao(ctx, tx, endereco.Endereco{CEP: e.CEP, Bairro: e.Bairro, Cidade: e.Cidade, UF: e.UF})
}

// FiltroRegioes: lista paginada das regiões.
type FiltroRegioes struct {
	Q       string
	Page    int
	PerPage int
}

// ListarRegioes devolve as regiões pela «ordem» e pelo nome (paginado).
func (s *Service) ListarRegioes(ctx context.Context, f FiltroRegioes) ([]RegiaoCarteira, int, error) {
	if err := perms.Require(ctx, PermCarteiraVer+"|"+PermCarteiraEditar+"|"+PermCarteiraTransferir); err != nil {
		return nil, 0, err
	}
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	var out []RegiaoCarteira
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("true")
		if f.Q != "" {
			c.Add(`(`+busca.SemAcento("r.nome")+` LIKE ? OR `+busca.SemAcento("r.cidade")+` LIKE ? OR `+busca.SemAcento("r.bairro")+` LIKE ?)`, busca.Contem(busca.Norm(f.Q)))
		}
		onde := ` WHERE ` + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM carteira_regioes r`+onde, c.Args...).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sqlRegioes+onde+` ORDER BY r.ordem, r.nome, r.id`+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out, err = lerRegioes(rows)
		return err
	})
	return out, total, err
}

// SalvarRegiao cria (id nulo) ou substitui uma região.
func (s *Service) SalvarRegiao(ctx context.Context, id uuid.UUID, in RegiaoCarteiraEntrada) (RegiaoCarteira, error) {
	if err := perms.Require(ctx, PermCarteiraEditar); err != nil {
		return RegiaoCarteira{}, err
	}
	if err := normalizarRegiao(&in); err != nil {
		return RegiaoCarteira{}, err
	}
	var out RegiaoCarteira
	pr := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		acao := "criar"
		if id != uuid.Nil { // a região de outra empresa é 404 antes de qualquer conferência do corpo
			acao = "editar"
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM carteira_regioes WHERE id = $1)`, id).Scan(&existe); err != nil {
				return err
			}
			if !existe {
				return apperr.NotFound("Região")
			}
		}
		if err := confereFuncionariosAtivos(ctx, tx, "vendedor_id", in.VendedorID); err != nil {
			return err
		}
		if in.SupervisorID != nil {
			if err := confereFuncionariosAtivos(ctx, tx, "supervisor_id", *in.SupervisorID); err != nil {
				return err
			}
		}
		var repetida bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM carteira_regioes WHERE nome = $1 AND id <> $2)`, in.Nome, id).Scan(&repetida); err != nil {
			return err
		}
		if repetida {
			return apperr.Invalid(map[string]string{"nome": "Já existe uma região com este nome."})
		}
		ativa := in.Ativa == nil || *in.Ativa
		var criador *uuid.UUID
		if pr.UserID != uuid.Nil {
			criador = &pr.UserID
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO carteira_regioes (id, nome, tipo, uf, cidade, bairro, cep_inicio, cep_fim, vendedor_id, supervisor_id, ordem, ativa, created_by)
				VALUES ($1, $2, $3, nullif($4,''), nullif($5,''), nullif($6,''), nullif($7,''), nullif($8,''), $9, $10, $11, $12, $13)`,
				id, in.Nome, in.Tipo, in.UF, in.Cidade, in.Bairro, in.CEPInicio, in.CEPFim, in.VendedorID, in.SupervisorID, in.Ordem, ativa, criador); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE carteira_regioes SET nome = $2, tipo = $3, uf = nullif($4,''), cidade = nullif($5,''), bairro = nullif($6,''),
				cep_inicio = nullif($7,''), cep_fim = nullif($8,''), vendedor_id = $9, supervisor_id = $10, ordem = $11, ativa = $12, updated_at = now() WHERE id = $1`,
			id, in.Nome, in.Tipo, in.UF, in.Cidade, in.Bairro, in.CEPInicio, in.CEPFim, in.VendedorID, in.SupervisorID, in.Ordem, ativa); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "carteira_regioes", id, acao, map[string]any{"nome": in.Nome, "tipo": in.Tipo, "vendedor_id": in.VendedorID}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sqlRegioes+` WHERE r.id = $1`, id)
		if err != nil {
			return err
		}
		lista, err := lerRegioes(rows)
		if err != nil {
			return err
		}
		out = lista[0]
		return nil
	})
	return out, err
}

// ExcluirRegiao apaga a região. Os clientes já atribuídos por ela continuam com o vendedor (a região só decide o cliente novo).
func (s *Service) ExcluirRegiao(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermCarteiraEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome string
		achou, err := db.Opcional(tx.QueryRow(ctx, `DELETE FROM carteira_regioes WHERE id = $1 RETURNING nome`, id), &nome)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.NotFound("Região")
		}
		return audit.Log(ctx, tx, "carteira_regioes", id, "excluir", map[string]any{"nome": nome})
	})
}
