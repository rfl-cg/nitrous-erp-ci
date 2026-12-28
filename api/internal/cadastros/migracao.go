package cadastros

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// ResultadoUpsert diz o que UpsertTx fez.
type ResultadoUpsert struct {
	ID      uuid.UUID
	Criada  bool
	PorNome bool // atualizou uma pessoa achada só pelo nome (a linha não tinha CPF/CNPJ)
}

// UpsertTx cria a pessoa ou atualiza a que já existe, dentro de uma transação aberta (migração de dados e importações em lote).
// A chave natural é o CPF/CNPJ no mesmo papel. Sem documento, só casa pelo nome (igual, sem diferença de caixa; o acento conta)
// quando houver um único candidato; com mais de um, recusa a linha, e o nome já criado neste lote (novosSemDocumento) nunca é
// reaproveitado: dois "João Silva" na mesma planilha são duas pessoas, não uma sobrescrevendo a outra.
// Na atualização só entram os campos preenchidos: o que a planilha não traz fica como estava.
func (s *Service) UpsertTx(ctx context.Context, tx pgx.Tx, papel Papel, in PessoaInput, novosSemDocumento map[string]bool) (ResultadoUpsert, error) {
	limparControles(&in)
	if err := s.validar(ctx, tx, papel, &in, nil); err != nil {
		return ResultadoUpsert{}, err
	}
	chaveNome := strings.ToLower(strings.TrimSpace(in.Nome))
	var id uuid.UUID
	var achou bool
	var err error
	if in.Documento != "" || !novosSemDocumento[chaveNome] {
		if id, achou, err = pessoaPorChave(ctx, tx, papel, in.Documento, in.Nome); err != nil {
			return ResultadoUpsert{}, err
		}
	}
	if !achou {
		if err := perms.Require(ctx, papel.perm("criar")); err != nil {
			return ResultadoUpsert{}, err
		}
		pr := authctx.Atual(ctx)
		id, err := criarTx(ctx, tx, s, papel, in, pr)
		if err == nil && in.Documento == "" && novosSemDocumento != nil {
			novosSemDocumento[chaveNome] = true
		}
		return ResultadoUpsert{ID: id, Criada: true}, err
	}
	if err := perms.Require(ctx, papel.perm("editar")); err != nil {
		return ResultadoUpsert{}, err
	}
	antes, err := obter(ctx, tx, papel, id, false)
	if err != nil {
		return ResultadoUpsert{}, err
	}
	return ResultadoUpsert{ID: id, PorNome: in.Documento == ""}, s.regravarTx(ctx, tx, papel, id, antes, sobrepor(antes.PessoaInput, in))
}

// regravarTx grava a pessoa que já existe com os dados novos, pelas regras do cadastro, e audita o que mudou.
func (s *Service) regravarTx(ctx context.Context, tx pgx.Tx, papel Papel, id uuid.UUID, antes Pessoa, novo PessoaInput) error {
	limparControles(&novo)
	if err := s.validar(ctx, tx, papel, &novo, antes.CamposExtras); err != nil {
		return err
	}
	if err := gravar(ctx, tx, id, antes.Codigo, novo); err != nil {
		return err
	}
	depois, err := obter(ctx, tx, papel, id, false)
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, string(papel), id, "atualizado", diff(antes, depois))
}

// AtualizarMigracaoTx atualiza a pessoa que a migração já criou, achada pelo mapa de ids e não pelo documento ou nome: quem mudou
// de documento na origem continua sendo a mesma ficha. Só entram os campos preenchidos.
func (s *Service) AtualizarMigracaoTx(ctx context.Context, tx pgx.Tx, papel Papel, id uuid.UUID, in PessoaInput) error {
	if err := perms.Require(ctx, papel.perm("editar")); err != nil {
		return err
	}
	limparControles(&in)
	if err := s.validar(ctx, tx, papel, &in, nil); err != nil {
		return err
	}
	antes, err := obter(ctx, tx, papel, id, false)
	if err != nil {
		return err
	}
	return s.regravarTx(ctx, tx, papel, id, antes, sobrepor(antes.PessoaInput, in))
}

// PessoaPorChave acha a pessoa pelo documento (ou, sem documento, pelo nome) para quem precisa ligar algo a ela.
// Nome com mais de um cadastro é erro: ligar a conta à pessoa errada é pior que recusar.
func PessoaPorChave(ctx context.Context, tx pgx.Tx, papel Papel, documento, nome string) (uuid.UUID, bool, error) {
	return pessoaPorChave(ctx, tx, papel, documento, nome)
}

func pessoaPorChave(ctx context.Context, tx pgx.Tx, papel Papel, documento, nome string) (uuid.UUID, bool, error) {
	var rows pgx.Rows
	var err error
	if doc := br.Doc(documento); doc != "" {
		rows, err = tx.Query(ctx, `SELECT id FROM pessoas WHERE papel = $1 AND documento = $2 AND deleted_at IS NULL LIMIT 2`, string(papel), doc)
	} else if strings.TrimSpace(nome) != "" {
		rows, err = tx.Query(ctx, `SELECT id FROM pessoas WHERE papel = $1 AND documento IS NULL AND deleted_at IS NULL AND lower(nome) = lower($2) LIMIT 2`, string(papel), strings.TrimSpace(nome))
	} else {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	switch {
	case err != nil:
		return uuid.Nil, false, err
	case len(ids) == 0:
		return uuid.Nil, false, nil
	case len(ids) > 1 && br.Doc(documento) != "":
		return uuid.Nil, false, apperr.Invalid(map[string]string{"documento": "Há mais de um cadastro com este CPF/CNPJ; resolva os repetidos antes de migrar."})
	case len(ids) > 1:
		return uuid.Nil, false, apperr.Invalid(map[string]string{"nome": "Há mais de um cadastro com este nome e nenhum CPF/CNPJ para decidir qual é; informe o documento na planilha."})
	}
	return ids[0], true, nil
}

// PessoaPorCodigoOuNome (quem chama TEM de conferir a permissão dela; aqui não há) é PessoaPorChave para quem lê uma planilha de documentos (importação de pedidos, V-02b): o CPF/CNPJ manda e,
// como em PessoaPorChave, repetido é erro; sem achar por ele (ou sem documento), vale o código do cadastro e depois o nome igual
// (nome ou razão social, sem diferenciar maiúsculas; mais de um é erro). Achou = false e sem erro quando nada bate.
func PessoaPorCodigoOuNome(ctx context.Context, tx pgx.Tx, papel Papel, documento, codigo, nome string) (uuid.UUID, bool, error) {
	if br.Doc(documento) != "" {
		if id, ok, err := pessoaPorChave(ctx, tx, papel, documento, ""); ok || err != nil {
			return id, ok, err
		}
	}
	achar := func(filtro string, arg any, rotulo string) (uuid.UUID, bool, error) {
		rows, err := tx.Query(ctx, `SELECT id FROM pessoas WHERE papel = $1 AND deleted_at IS NULL AND `+filtro+` LIMIT 2`, string(papel), arg)
		if err != nil {
			return uuid.Nil, false, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		switch {
		case err != nil:
			return uuid.Nil, false, err
		case len(ids) == 0:
			return uuid.Nil, false, nil
		case len(ids) > 1:
			return uuid.Nil, false, apperr.InvalidMsg("Há mais de um cadastro com " + rotulo + ". Use o CPF/CNPJ ou o código.")
		}
		return ids[0], true, nil
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(codigo), 10, 64); err == nil {
		if id, ok, err := achar("codigo = $2", n, "o código "+strings.TrimSpace(codigo)); ok || err != nil {
			return id, ok, err
		}
	}
	if nome = strings.TrimSpace(nome); nome != "" {
		return achar("(lower(nome) = lower($2) OR lower(coalesce(razao_social,'')) = lower($2))", nome, "o nome '"+nome+"'")
	}
	return uuid.Nil, false, nil
}

// sobrepor devolve a base com os campos preenchidos de novo por cima.
func sobrepor(base, novo PessoaInput) PessoaInput {
	texto := func(dst *string, v string) {
		if strings.TrimSpace(v) != "" {
			*dst = v
		}
	}
	texto(&base.Nome, novo.Nome)
	texto(&base.RazaoSocial, novo.RazaoSocial)
	texto(&base.RG, novo.RG)
	texto(&base.DataNascimento, novo.DataNascimento)
	texto(&base.IM, novo.IM)
	texto(&base.Suframa, novo.Suframa)
	texto(&base.Responsavel, novo.Responsavel)
	texto(&base.Email, novo.Email)
	texto(&base.Telefone, novo.Telefone)
	texto(&base.Celular, novo.Celular)
	texto(&base.Fax, novo.Fax)
	texto(&base.Site, novo.Site)
	texto(&base.Observacoes, novo.Observacoes)
	if strings.TrimSpace(novo.Documento) != "" {
		base.Documento = novo.Documento
	}
	if strings.TrimSpace(novo.IE) != "" || novo.IEIsento {
		base.IE, base.IEIsento = novo.IE, novo.IEIsento
	}
	if novo.TipoContribuinte != nil {
		base.TipoContribuinte = novo.TipoContribuinte
	}
	if novo.LimiteCredito != nil {
		base.LimiteCredito = novo.LimiteCredito
	}
	// só a migração do GestãoClick pela API traz vendedor e «pode ultrapassar o limite» (a planilha não os preenche)
	if novo.VendedorID != nil {
		base.VendedorID = novo.VendedorID
	}
	if novo.PermiteExcederLimite {
		base.PermiteExcederLimite = true
	}
	if novo.Ativo != nil {
		base.Ativo = novo.Ativo
	}
	if len(novo.Enderecos) > 0 {
		base.Enderecos = novo.Enderecos
	}
	if len(novo.Contatos) > 0 {
		base.Contatos = novo.Contatos
	}
	return base
}
