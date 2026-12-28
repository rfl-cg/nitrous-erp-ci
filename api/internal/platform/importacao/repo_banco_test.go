package importacao_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/migrations"
)

// TestRepoCriarLerListar prova o Repo com a RLS do papel da aplicação: grava o rascunho, lê (estrito), lista (perdoa linha a linha)
// e a outra empresa não enxerga nada.
func TestRepoCriarLerListar(t *testing.T) {
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL := urls.Admin, urls.App
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d, err := db.Open(ctx, appURL, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)

	empresa, outra := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{empresa, outra} {
		if _, err := d.Sys.Exec(ctx, `INSERT INTO tenants (id, nome) VALUES ($1, 'Teste DUP-151')`, id); err != nil {
			t.Fatal(err)
		}
	}
	ator := uuid.New()
	ctxEmpresa := authctx.With(ctx, authctx.Principal{TenantID: empresa, UserID: ator})
	ctxOutra := authctx.With(ctx, authctx.Principal{TenantID: outra, UserID: uuid.New()})

	var repo importacao.Repo
	r := importacao.Rascunho{ID: uuid.New(), Entidade: "dup151_teste", Arquivo: "clientes.xlsx", Colunas: []string{"Nome", "CNPJ"},
		Mapeamento: map[string]string{"Nome": "nome"}, Linhas: [][]string{{"Ana", "1"}, {"Bia", "2"}}, Total: 2}
	if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error { return repo.Criar(ctxEmpresa, tx, r) }); err != nil {
		t.Fatal(err)
	}

	t.Run("lê o rascunho", func(t *testing.T) {
		var reg importacao.Registro
		var vista string
		err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
			var err error
			reg, err = repo.Ler(ctxEmpresa, tx, r.ID, func(e string) error { vista = e; return nil })
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if vista != "dup151_teste" || reg.Status != "mapeamento" || reg.Arquivo != "clientes.xlsx" || reg.Total != 2 || reg.Importados != 0 ||
			len(reg.Colunas) != 2 || reg.Mapeamento["Nome"] != "nome" || len(reg.Linhas) != 2 || reg.Linhas[1][0] != "Bia" ||
			reg.Erros == nil || len(reg.Erros) != 0 || reg.ConcluidaEm != nil {
			t.Errorf("registro inesperado: %+v (vista %q)", reg, vista)
		}
		var criador uuid.UUID
		if err := d.Sys.QueryRow(ctx, `SELECT created_by FROM importacoes WHERE id = $1`, r.ID).Scan(&criador); err != nil || criador != ator {
			t.Errorf("created_by = %v (%v), quer %v", criador, err, ator)
		}
	})

	t.Run("a autorização do módulo sai antes do JSON", func(t *testing.T) {
		if _, err := d.Sys.Exec(ctx, `UPDATE importacoes SET linhas = '"não é lista"' WHERE id = $1`, r.ID); err != nil {
			t.Fatal(err)
		}
		recusa := errors.New("sem permissão")
		err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
			_, err := repo.Ler(ctxEmpresa, tx, r.ID, func(string) error { return recusa })
			return err
		})
		if !errors.Is(err, recusa) {
			t.Errorf("err = %v, quer a recusa do módulo (antes de decodificar)", err)
		}
		// detalhe estrito (ROB-53): jsonb ilegível devolve erro, sem o conteúdo
		err = d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
			_, err := repo.Ler(ctxEmpresa, tx, r.ID, nil)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "importacoes.linhas: JSON inválido no banco") || strings.Contains(err.Error(), "lista") {
			t.Errorf("err = %v, quer erro de importacoes.linhas sem o conteúdo", err)
		}
	})

	t.Run("id inexistente ou de outra empresa é não encontrada", func(t *testing.T) {
		for nome, c := range map[string]context.Context{"inexistente": ctxEmpresa, "outra empresa (RLS)": ctxOutra} {
			id := r.ID
			if nome == "inexistente" {
				id = uuid.New()
			}
			err := d.Tx(c, func(tx pgx.Tx) error {
				_, err := repo.Ler(c, tx, id, nil)
				return err
			})
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Kind != apperr.KindNotFound {
				t.Errorf("%s: err = %v, quer não encontrada", nome, err)
			}
		}
	})

	t.Run("lista perdoa a linha ilegível e respeita entidade, limite e empresa", func(t *testing.T) {
		boa := importacao.Rascunho{ID: uuid.New(), Entidade: "dup151_teste", Arquivo: "b.xlsx", Colunas: []string{"A"}, Mapeamento: map[string]string{}, Linhas: [][]string{{"x"}}, Total: 1}
		if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error { return repo.Criar(ctxEmpresa, tx, boa) }); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Sys.Exec(ctx, `UPDATE importacoes SET erros = '"quebrado"' WHERE id = $1`, r.ID); err != nil {
			t.Fatal(err)
		}
		var lista, vazia, limitada, deOutra []importacao.Importacao
		err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
			var err error
			if lista, err = repo.Listar(ctxEmpresa, tx, "dup151_teste", 50); err != nil {
				return err
			}
			if vazia, err = repo.Listar(ctxEmpresa, tx, "dup151_nenhuma", 50); err != nil {
				return err
			}
			limitada, err = repo.Listar(ctxEmpresa, tx, "dup151_teste", 1)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(lista) != 2 || lista[0].ID != boa.ID || lista[1].ID != r.ID {
			t.Fatalf("lista = %+v, quer as duas, a mais nova primeiro", lista)
		}
		for _, i := range lista {
			if i.Erros == nil || len(i.Erros) != 0 || i.Colunas == nil || i.Mapeamento == nil || i.Campos == nil || i.Amostra == nil {
				t.Errorf("campos de lista devem voltar vazios, não nulos: %+v", i)
			}
		}
		if vazia == nil || len(vazia) != 0 || len(limitada) != 1 {
			t.Errorf("vazia = %#v, limitada = %d", vazia, len(limitada))
		}
		if err := d.Tx(ctxOutra, func(tx pgx.Tx) error {
			var err error
			deOutra, err = repo.Listar(ctxOutra, tx, "dup151_teste", 50)
			return err
		}); err != nil || len(deOutra) != 0 {
			t.Errorf("outra empresa vê %d importações (%v)", len(deOutra), err)
		}
	})

	t.Run("grava o mapeamento, conclui e a outra empresa não mexe (RLS)", func(t *testing.T) {
		nova := importacao.Rascunho{ID: uuid.New(), Entidade: "dup222_teste", Arquivo: "c.xlsx", Colunas: []string{"Nome", "Fone"},
			Mapeamento: map[string]string{}, Linhas: [][]string{{"Ana", "1"}, {"Bia", "2"}, {"Cris", "3"}}, Total: 3}
		if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error { return repo.Criar(ctxEmpresa, tx, nova) }); err != nil {
			t.Fatal(err)
		}
		le := func(c context.Context) (importacao.Registro, error) {
			var reg importacao.Registro
			err := d.Tx(c, func(tx pgx.Tx) error {
				var err error
				reg, err = repo.Ler(c, tx, nova.ID, nil)
				return err
			})
			return reg, err
		}
		// outra empresa: a RLS esconde a linha, o UPDATE não acha nada e o mapeamento da empresa segue como estava
		if err := d.Tx(ctxOutra, func(tx pgx.Tx) error {
			return repo.GravarMapeamento(ctxOutra, tx, nova.ID, map[string]string{"X": "y"})
		}); err != nil {
			t.Fatal(err)
		}
		if reg, err := le(ctxEmpresa); err != nil || len(reg.Mapeamento) != 0 {
			t.Fatalf("a outra empresa mexeu no mapeamento: %+v (%v)", reg.Mapeamento, err)
		}
		if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
			return repo.GravarMapeamento(ctxEmpresa, tx, nova.ID, map[string]string{"Nome": "nome", "Fone": "telefone"})
		}); err != nil {
			t.Fatal(err)
		}
		reg, err := le(ctxEmpresa)
		if err != nil || reg.Mapeamento["Nome"] != "nome" || reg.Mapeamento["Fone"] != "telefone" || reg.Status != importacao.StatusMapeamento {
			t.Fatalf("mapeamento = %+v, status %q (%v)", reg.Mapeamento, reg.Status, err)
		}

		erros := []importacao.LinhaErro{{Linha: 3, Nome: "Cris", Erros: []string{"Telefone inválido."}}}
		if err := d.Tx(ctxOutra, func(tx pgx.Tx) error { return repo.Concluir(ctxOutra, tx, nova.ID, 9, nil) }); err != nil {
			t.Fatal(err)
		}
		if reg, err = le(ctxEmpresa); err != nil || reg.Status != importacao.StatusMapeamento || reg.Importados != 0 {
			t.Fatalf("a outra empresa concluiu a importação: %q, %d (%v)", reg.Status, reg.Importados, err)
		}
		if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error { return repo.Concluir(ctxEmpresa, tx, nova.ID, 2, erros) }); err != nil {
			t.Fatal(err)
		}
		if reg, err = le(ctxEmpresa); err != nil {
			t.Fatal(err)
		}
		if reg.Status != importacao.StatusConcluida || reg.Importados != 2 || len(reg.Linhas) != 0 || reg.ConcluidaEm == nil ||
			len(reg.Erros) != 1 || reg.Erros[0].Linha != 3 || reg.Erros[0].Nome != "Cris" || reg.Erros[0].Erros[0] != "Telefone inválido." {
			t.Errorf("registro concluído inesperado: %+v", reg)
		}
		// erros nil grava a lista vazia (nunca `null`)
		if err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error { return repo.Concluir(ctxEmpresa, tx, nova.ID, 3, nil) }); err != nil {
			t.Fatal(err)
		}
		var bruto string
		if err := d.Sys.QueryRow(ctx, `SELECT erros::text FROM importacoes WHERE id = $1`, nova.ID).Scan(&bruto); err != nil || bruto != "[]" {
			t.Errorf("erros = %q (%v), quer []", bruto, err)
		}
	})
}
