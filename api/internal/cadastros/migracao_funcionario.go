package cadastros

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// FuncionarioMigracao é o funcionário (vendedor) vindo de outro sistema: só a ficha, nunca o acesso ao Nitrous.
type FuncionarioMigracao struct {
	Nome     string
	CPF      string
	Email    string
	Telefone string
	Celular  string
	// Observacoes guarda o que não coube nos campos
	Observacoes string
	Ativo       bool
	Lojas       []uuid.UUID
}

// FuncionarioMigracaoTx cria o funcionário sem acesso ao sistema, numa transação aberta (migração de dados). Se já existir um
// com o mesmo CPF (ou, sem CPF, um único com o mesmo nome), devolve esse, sem mexer nele. O acesso (usuário, senha, grupo)
// fica para o cadastro, porque convidar alguém é decisão de quem administra.
func (s *Service) FuncionarioMigracaoTx(ctx context.Context, tx pgx.Tx, in FuncionarioMigracao) (uuid.UUID, bool, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.criar"); err != nil {
		return uuid.Nil, false, err
	}
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	in.CPF = br.Digits(in.CPF)
	if in.CPF != "" && !br.ValidCPF(in.CPF) {
		in.CPF = "" // CPF errado no outro sistema não impede a ficha: entra sem ele
	}
	in.Email = texto.NormalizarEmail(in.Email)
	if in.Email != "" && !texto.EmailValido(in.Email) {
		in.Email = ""
	}
	if len(in.Lojas) == 0 {
		f.Add("lojas", "Nenhuma loja para o funcionário.")
	}
	if err := f.Err(); err != nil {
		return uuid.Nil, false, err
	}
	var ids []uuid.UUID
	var rows pgx.Rows
	var err error
	if in.CPF != "" {
		rows, err = tx.Query(ctx, `SELECT id FROM funcionarios WHERE cpf = $1 AND deleted_at IS NULL LIMIT 2`, in.CPF)
	} else {
		rows, err = tx.Query(ctx, `SELECT id FROM funcionarios WHERE lower(nome) = lower($1) AND deleted_at IS NULL LIMIT 2`, in.Nome)
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	if ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
		return uuid.Nil, false, err
	}
	if len(ids) == 1 {
		return ids[0], false, nil
	}
	if len(ids) > 1 && in.CPF == "" {
		return uuid.Nil, false, apperr.Invalid(map[string]string{"nome": "Há mais de um funcionário com este nome; confira o cadastro."})
	}
	pr := authctx.Atual(ctx)
	cod, err := numeracao.ProximoCadastro(ctx, tx, numeracao.Funcionario)
	if err != nil {
		return uuid.Nil, false, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO funcionarios (id, tenant_id, codigo, nome, created_by) VALUES ($1, app_tenant(), $2, $3, $4)`, id, cod, in.Nome, pr.AtorID()); err != nil {
		return uuid.Nil, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE funcionarios SET cpf = $2, email = $3, telefone = $4, celular1 = $5, ativo = $6, observacoes = $7, updated_at = now() WHERE id = $1`,
		id, num.Nz(in.CPF), num.Nz(in.Email), num.Nz(in.Telefone), num.Nz(in.Celular), in.Ativo, num.Nz(in.Observacoes)); err != nil {
		return uuid.Nil, false, err
	}
	for _, l := range in.Lojas {
		if _, err := tx.Exec(ctx, `INSERT INTO funcionario_lojas (tenant_id, funcionario_id, loja_id) VALUES (app_tenant(), $1, $2)`, id, l); err != nil {
			return uuid.Nil, false, err
		}
	}
	return id, true, audit.Log(ctx, tx, "funcionario", id, "criado", map[string]any{"origem": "migracao"})
}
