package cadastros

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

const maxAnexo = 5 << 20

// MaxAnexo é o teto comum de um anexo, para as rotas de outros módulos que usam o mesmo motor.
const MaxAnexo = maxAnexo

// maxAnexoFuncionario: documentos de admissão passam dos 5 MB (decisão 13 das configurações). A foto fica no limite comum.
const maxAnexoFuncionario = 10 << 20

func limiteAnexo(entidade string, foto bool) int {
	if entidade == "funcionario" && !foto {
		return maxAnexoFuncionario
	}
	return maxAnexo
}

// maxAnexosLancamento limita quantos arquivos um lançamento financeiro guarda (GAP-01).
const maxAnexosLancamento = 20

// maxAnexosCotacao é o limite da referência para os anexos internos de uma cotação.
const maxAnexosCotacao = 10

// EntidadePendenciaContador é a pendência entre o contador e a empresa (CT-09). O anexo faz parte da conversa, como a mensagem:
// os dois lados anexam enquanto ela está aberta e ninguém exclui.
const EntidadePendenciaContador = "contab_pendencia"

const maxAnexosPendencia = 10

// mimesDocumento são os tipos aceitos nos anexos que só levam documento (lançamento financeiro e pendência do contador), conferidos
// pelos bytes iniciais (não pelo nome).
var mimesDocumento = map[string]bool{"application/pdf": true, "image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// conferirPedido vale só para entidade "pedido": o anexo segue a etapa do documento (orçamento pede vendas.orcamentos.*,
// venda pede vendas.vendas.*); quem só tem orçamento não lê nem mexe em anexo de venda (SEG-15, auditoria L9).
func conferirPedido(ctx context.Context, tx pgx.Tx, id uuid.UUID, acao string) error {
	var etapa string
	if err := tx.QueryRow(ctx, `SELECT etapa FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&etapa); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cadastro")
		}
		return err
	}
	dom, perm := acesso.DomVendas, "vendas.vendas."+acao
	if etapa == "orcamento" {
		dom, perm = acesso.DomOrcamentos, "vendas.orcamentos."+acao
	}
	if err := perms.Require(ctx, perm); err != nil {
		return err
	}
	// PERM-05: o anexo do documento segue o escopo de registro dele (fora do escopo da pessoa, 404 como o documento).
	return acesso.ExigirRegistro(ctx, tx, dom, operacaoDoAnexo(acao), id, "Cadastro")
}

// operacaoDoAnexo leva a ação do anexo («ver» ou «editar») à operação do escopo de registro (PERM-05).
func operacaoDoAnexo(acao string) acesso.Operacao {
	if acao == "ver" {
		return acesso.OpVer
	}
	return acesso.OpEditar
}

// conferirLancamento vale só para entidade "lancamento": exige a permissão do lado do lançamento (pagar ou
// receber), e, ao alterar, que o período financeiro da competência não esteja fechado (OE-01).
func conferirLancamento(ctx context.Context, tx pgx.Tx, id uuid.UUID, acao string, altera bool) error {
	var tipo string
	var comp time.Time
	if err := tx.QueryRow(ctx, `SELECT tipo, competencia FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&tipo, &comp); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cadastro")
		}
		return err
	}
	if err := perms.Require(ctx, "financeiro."+tipo+"."+acao); err != nil {
		return err
	}
	if tipo == "receber" { // PERM-05: o anexo da conta a receber segue o escopo dela
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomReceber, operacaoDoAnexo(acao), id, "Cadastro"); err != nil {
			return err
		}
	}
	if altera {
		return fechamento.Conferir(ctx, tx, fechamento.Financeiro, comp)
	}
	return nil
}

type Anexo struct {
	ID       uuid.UUID `json:"id"`
	Nome     string    `json:"nome"`
	Mime     string    `json:"mime"`
	Tamanho  int64     `json:"tamanho"`
	CriadoEm time.Time `json:"criado_em"`
}

// entidades que aceitam anexos e a permissão de cada uma
func permEntidade(entidade, acao string) (string, error) {
	switch entidade {
	case "cliente", "fornecedor", "transportadora":
		return Papel(entidade).perm(acao), nil
	case "funcionario":
		return "cadastros.funcionarios." + acao, nil
	case "produto":
		return "itens.produtos." + acao, nil
	case "servico":
		return "itens.servicos." + acao, nil
	case "comunicado":
		// LX-12: quem recebeu o comunicado vê o anexo (o conferir é do «existe»); só quem publica anexa e remove
		if acao == "ver" {
			return "", nil
		}
		return "comunicados.publicar", nil
	case "pedido":
		if acao == "ver" {
			return "vendas.vendas.ver|vendas.orcamentos.ver", nil
		}
		return "vendas.vendas.editar|vendas.orcamentos.editar", nil
	case EntidadePendenciaContador: // o lado da empresa; o contador entra pelas rotas do portal, que conferem o escopo dele
		return "config.contabilidade", nil
	case "compra":
		return "estoque.compras." + acao, nil
	case "cotacao": // interno: não aparece na página de resposta do fornecedor; acompanha a compra gerada
		return "estoque.cotacoes." + acao, nil
	case "lancamento":
		if acao == "ver" {
			return "financeiro.pagar.ver|financeiro.receber.ver", nil
		}
		return "financeiro.pagar.editar|financeiro.receber.editar", nil
	}
	return "", apperr.InvalidMsg("Entidade inválida para anexos.")
}

func tabelaEntidade(entidade string) string {
	if entidade == "funcionario" {
		return "funcionarios"
	}
	if entidade == "produto" || entidade == "servico" {
		return "itens"
	}
	if entidade == "pedido" {
		return "pedidos"
	}
	if entidade == "lancamento" {
		return "lancamentos"
	}
	if entidade == "compra" {
		return "compras"
	}
	if entidade == "cotacao" {
		return "cotacoes"
	}
	if entidade == EntidadePendenciaContador {
		return "contab_pendencias"
	}
	return "pessoas"
}

// exigir confere a permissão de um anexo; vazia (anexo de comunicado) não exige permissão, só o que o «existe» confere.
func exigir(ctx context.Context, perm string) error {
	if perm == "" {
		return nil
	}
	return perms.Require(ctx, perm)
}

func (s *Service) existe(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID, acao string) error {
	if entidade == "comunicado" {
		// ver: quem recebeu o comunicado ou quem o gere dentro do alcance das suas lojas (Service.GestaoDeAnexo); anexar e remover: só
		// quem o gere (ter recebido o comunicado de outra pessoa não dá o direito de mexer nos anexos dele)
		pr := authctx.Atual(ctx)
		var ok bool
		var err error
		if acao == "ver" {
			err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM comunicado_destinatarios WHERE comunicado_id = $1 AND user_id = $2)`, id, pr.UserID).Scan(&ok)
		}
		if err == nil && !ok {
			if gere := s.GestaoDeAnexo[entidade]; gere != nil {
				ok, err = gere(ctx, tx, id)
			}
		}
		if err == nil && !ok {
			err = apperr.NotFound("Comunicado")
		}
		return err
	}
	if entidade == EntidadePendenciaContador {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM contab_pendencias WHERE id = $1`, id).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Pendência")
			}
			return err
		}
		if acao == "editar" && status == "resolvida" {
			return apperr.Conflict("Esta pendência já foi resolvida.")
		}
		return nil
	}
	var ok bool
	q := `SELECT EXISTS(SELECT 1 FROM ` + tabelaEntidade(entidade) + ` WHERE id = $1 AND deleted_at IS NULL`
	args := []any{id}
	if entidade == "produto" || entidade == "servico" {
		q += ` AND tipo = $2`
		args = append(args, entidade)
	} else if entidade != "funcionario" && entidade != "pedido" && entidade != "lancamento" && entidade != "compra" && entidade != "cotacao" {
		q += ` AND papel = $2`
		args = append(args, entidade)
	}
	if err := tx.QueryRow(ctx, q+`)`, args...).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Cadastro")
	}
	// documentos de uma loja: só quem tem acesso a ela
	if entidade == "pedido" || entidade == "lancamento" || entidade == "compra" || entidade == "cotacao" || entidade == "os" {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM `+tabelaEntidade(entidade)+` WHERE id = $1`, id).Scan(&loja); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if entidade == "cotacao" { // PERM-05: o anexo da cotação segue o escopo dela
			return acesso.ExigirRegistro(ctx, tx, acesso.DomCotacoes, operacaoDoAnexo(acao), id, "Cadastro")
		}
		return nil
	}
	if entidade == "cliente" { // PERM-05: anexo (e foto) de cliente fora da carteira da pessoa: 404
		return acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, operacaoDoAnexo(acao), id, "Cadastro")
	}
	return nil
}

func (s *Service) ListarAnexos(ctx context.Context, entidade string, id uuid.UUID) ([]Anexo, error) {
	p, err := permEntidade(entidade, "ver")
	if err != nil {
		return nil, err
	}
	if err := exigir(ctx, p); err != nil {
		return nil, err
	}
	var out []Anexo
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.existe(ctx, tx, entidade, id, "ver"); err != nil {
			return err
		}
		if entidade == "lancamento" {
			if err := conferirLancamento(ctx, tx, id, "ver", false); err != nil {
				return err
			}
		}
		if entidade == "pedido" {
			if err := conferirPedido(ctx, tx, id, "ver"); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, mime, tamanho, created_at FROM anexos WHERE entidade = $1 AND entidade_id = $2 ORDER BY created_at DESC`, entidade, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Anexo])
		return err
	})
	if out == nil {
		out = []Anexo{}
	}
	return out, err
}

// SalvarArquivo grava um anexo. Com foto=true, o arquivo vira a foto do cadastro (só imagens).
func (s *Service) SalvarArquivo(ctx context.Context, st storage.Storage, entidade string, id uuid.UUID, nome string, data []byte, foto bool, versoes ...*time.Time) (Anexo, error) {
	p, err := permEntidade(entidade, "editar")
	if err != nil {
		return Anexo{}, err
	}
	if err := perms.Require(ctx, p); err != nil {
		return Anexo{}, err
	}
	return s.gravarArquivo(ctx, st, entidade, id, nome, data, foto, versoes...)
}

// SalvarMinhaFoto (ONB-03) é a foto que a própria pessoa envia: vale só para o funcionário ligado à conta dela, sem pedir a permissão
// de editar funcionários (o fluxo curto do convidado).
func (s *Service) SalvarMinhaFoto(ctx context.Context, st storage.Storage, nome string, data []byte) (Anexo, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return Anexo{}, err
	}
	var id uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM funcionarios WHERE user_id = $1 AND deleted_at IS NULL`, p.UserID).Scan(&id)
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Anexo{}, apperr.NotFound("Funcionário")
		}
		return Anexo{}, err
	}
	return s.gravarArquivo(ctx, st, "funcionario", id, nome, data, true)
}

// AnexarConferido grava o anexo para o módulo que já conferiu quem pode (o portal do contador, que não usa as permissões da empresa).
// As regras da entidade (existe, limite, tipo) continuam valendo.
func (s *Service) AnexarConferido(ctx context.Context, st storage.Storage, entidade string, id uuid.UUID, nome string, data []byte) (Anexo, error) {
	return s.gravarArquivo(ctx, st, entidade, id, nome, data, false)
}

// BaixarConferido devolve o anexo que é mesmo daquele registro, para o módulo que já conferiu quem pode.
func (s *Service) BaixarConferido(ctx context.Context, st storage.Storage, entidade string, id, anexo uuid.UUID) (Anexo, []byte, error) {
	var a Anexo
	var key string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, nome, mime, tamanho, created_at, storage_key FROM anexos WHERE id = $1 AND entidade = $2 AND entidade_id = $3`, anexo, entidade, id).
			Scan(&a.ID, &a.Nome, &a.Mime, &a.Tamanho, &a.CriadoEm, &key)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo")
		}
		return err
	})
	if err != nil {
		return a, nil, err
	}
	data, err := st.Get(ctx, key)
	return a, data, err
}

// gravarArquivo grava o anexo ou a foto depois que quem chamou conferiu a permissão.
func (s *Service) gravarArquivo(ctx context.Context, st storage.Storage, entidade string, id uuid.UUID, nome string, data []byte, foto bool, versoes ...*time.Time) (Anexo, error) {
	if len(data) == 0 {
		return Anexo{}, apperr.InvalidMsg("Arquivo vazio.")
	}
	if limite := limiteAnexo(entidade, foto); len(data) > limite {
		return Anexo{}, apperr.InvalidMsg(fmt.Sprintf("O arquivo passa de %d MB.", limite>>20))
	}
	mime := http.DetectContentType(data)
	if (entidade == "lancamento" || entidade == EntidadePendenciaContador) && !mimesDocumento[mime] {
		return Anexo{}, apperr.InvalidMsg("Envie um PDF ou uma imagem (JPG, PNG, GIF ou WebP).")
	}
	if foto && !strings.HasPrefix(mime, "image/") {
		return Anexo{}, apperr.InvalidMsg("A foto precisa ser uma imagem (JPG, PNG ou GIF).")
	}
	pr := authctx.Atual(ctx)
	a := Anexo{ID: uuid.Must(uuid.NewV7()), Nome: texto.NomeEnviado(nome), Mime: mime, Tamanho: int64(len(data)), CriadoEm: time.Now()}
	key := pr.TenantID.String() + "/" + entidade + "/" + id.String() + "/" + a.ID.String()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.existe(ctx, tx, entidade, id, "editar"); err != nil {
			return err
		}
		if entidade == "lancamento" {
			if err := conferirLancamento(ctx, tx, id, "editar", true); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM anexos WHERE entidade = 'lancamento' AND entidade_id = $1`, id).Scan(&n); err != nil {
				return err
			}
			if n >= maxAnexosLancamento {
				return apperr.InvalidMsg("Este lançamento já tem 20 anexos. Exclua algum para enviar outro.")
			}
		}
		if entidade == "pedido" {
			if err := conferirPedido(ctx, tx, id, "editar"); err != nil {
				return err
			}
		}
		if entidade == "cotacao" {
			var n int
			// a linha da cotação trava para dois envios ao mesmo tempo não passarem do limite
			if _, err := tx.Exec(ctx, `SELECT 1 FROM cotacoes WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM anexos WHERE entidade = 'cotacao' AND entidade_id = $1`, id).Scan(&n); err != nil {
				return err
			}
			if n >= maxAnexosCotacao {
				return apperr.InvalidMsg("Esta cotação já tem 10 anexos. Exclua algum para enviar outro.")
			}
		}
		if entidade == EntidadePendenciaContador {
			var n int
			var status string
			// a linha da pendência trava: dois envios ao mesmo tempo não passam do limite, e a baixa feita no meio vale
			if err := tx.QueryRow(ctx, `SELECT status FROM contab_pendencias WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&status); err != nil {
				return err
			}
			if status == "resolvida" {
				return apperr.Conflict("Esta pendência já foi resolvida.")
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM anexos WHERE entidade = $1 AND entidade_id = $2`, entidade, id).Scan(&n); err != nil {
				return err
			}
			if n >= maxAnexosPendencia {
				return apperr.InvalidMsg("Esta pendência já tem 10 anexos.")
			}
		}
		if foto && entidade == "funcionario" && len(versoes) > 0 {
			if err := edicao.ConferirLinha(ctx, tx, versoes[0], "Funcionário", `SELECT updated_at FROM funcionarios WHERE id=$1 AND deleted_at IS NULL FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
		}
		if err := st.Put(ctx, key, data); err != nil {
			return err
		}
		ent := entidade
		if foto {
			ent = entidade + ":foto"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`,
			a.ID, ent, id, a.Nome, a.Mime, a.Tamanho, key, pr.AtorID()); err != nil {
			return err
		}
		if foto {
			if _, err := tx.Exec(ctx, `UPDATE `+tabelaEntidade(entidade)+` SET foto_key = $2 WHERE id = $1`, id, a.ID.String()); err != nil {
				return err
			}
			return audit.Log(ctx, tx, entidade, id, "foto_alterada", nil)
		}
		return audit.Log(ctx, tx, entidade, id, "anexo_adicionado", map[string]any{"arquivo": a.Nome})
	})
	if avisar := s.AoAnexar[entidade]; err == nil && !foto && avisar != nil {
		avisar(ctx, id, a) // depois do commit: o aviso nunca desfaz o anexo
	}
	return a, err
}

// CopiarAnexos duplica, na transação de quem chama, os anexos de um documento em outro (a cotação que vira compra). Cada
// cópia tem linha e arquivo próprios: excluir num documento não mexe no outro. Quem chama já conferiu a permissão.
//
// Devolve as chaves gravadas (mesmo com erro: se a transação desfizer, quem chama as apaga com storage.Remover) e os nomes
// dos anexos cujo arquivo sumiu do armazenamento, que ficam de fora sem impedir o resto.
func CopiarAnexos(ctx context.Context, tx pgx.Tx, st storage.Storage, de string, deID uuid.UUID, para string, paraID uuid.UUID) (gravadas, faltaram []string, err error) {
	rows, err := tx.Query(ctx, `SELECT nome, mime, tamanho, storage_key FROM anexos WHERE entidade = $1 AND entidade_id = $2 ORDER BY created_at, id`, de, deID)
	if err != nil {
		return nil, nil, err
	}
	type origem struct {
		Nome, Mime string
		Tamanho    int64
		Chave      string
	}
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[origem])
	if err != nil {
		return nil, nil, err
	}
	pr := authctx.Atual(ctx)
	for _, a := range lista {
		data, err := st.Get(ctx, a.Chave)
		if errors.Is(err, fs.ErrNotExist) {
			slog.WarnContext(ctx, "anexo sem arquivo no armazenamento", "chave", a.Chave)
			faltaram = append(faltaram, a.Nome)
			continue
		}
		if err != nil {
			return gravadas, faltaram, err
		}
		id := uuid.Must(uuid.NewV7())
		chave := pr.TenantID.String() + "/" + para + "/" + paraID.String() + "/" + id.String()
		gravadas = append(gravadas, chave)
		if err := st.Put(ctx, chave, data); err != nil {
			return gravadas, faltaram, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`,
			id, para, paraID, a.Nome, a.Mime, a.Tamanho, chave, pr.AtorID()); err != nil {
			return gravadas, faltaram, err
		}
	}
	return gravadas, faltaram, nil
}

// BaixarArquivo devolve o conteúdo de um anexo ou foto (o RLS garante que é do tenant).
func (s *Service) BaixarArquivo(ctx context.Context, st storage.Storage, id uuid.UUID) (Anexo, []byte, error) {
	var a Anexo
	var entidade, key string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var eid uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id, nome, mime, tamanho, created_at, entidade, entidade_id, storage_key FROM anexos WHERE id = $1`, id).
			Scan(&a.ID, &a.Nome, &a.Mime, &a.Tamanho, &a.CriadoEm, &entidade, &eid, &key); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Arquivo")
			}
			return err
		}
		base := strings.TrimSuffix(entidade, ":foto")
		p, err := permEntidade(base, "ver")
		if err != nil {
			return err
		}
		if err := exigir(ctx, p); err != nil {
			return err
		}
		if err := s.existe(ctx, tx, base, eid, "ver"); err != nil {
			return err
		}
		if base == "lancamento" {
			return conferirLancamento(ctx, tx, eid, "ver", false)
		}
		if base == "pedido" {
			return conferirPedido(ctx, tx, eid, "ver")
		}
		return nil
	})
	if err != nil {
		return a, nil, err
	}
	data, err := st.Get(ctx, key)
	return a, data, err
}

func (s *Service) ExcluirAnexo(ctx context.Context, st storage.Storage, id uuid.UUID, versao *time.Time) (time.Time, error) {
	var atualizado time.Time
	var chave string // a chave do arquivo só é apagada depois do commit: se a transação desfizer, a linha volta e o arquivo continua (ROB-66)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var entidade, key, nome string
		var eid uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT entidade, entidade_id, storage_key, nome FROM anexos WHERE id = $1`, id).Scan(&entidade, &eid, &key, &nome); err != nil {
			return apperr.NotFound("Arquivo")
		}
		base := strings.TrimSuffix(entidade, ":foto")
		if base == EntidadePendenciaContador {
			return apperr.Conflict("O anexo faz parte da conversa da pendência e não é excluído.")
		}
		p, err := permEntidade(base, "editar")
		if err != nil {
			return err
		}
		if err := perms.Require(ctx, p); err != nil {
			return err
		}
		if err := s.existe(ctx, tx, base, eid, "editar"); err != nil {
			return err
		}
		if base == "lancamento" {
			if err := conferirLancamento(ctx, tx, eid, "editar", true); err != nil {
				return err
			}
		}
		if base == "pedido" {
			if err := conferirPedido(ctx, tx, eid, "editar"); err != nil {
				return err
			}
		}
		fotoItem := strings.HasSuffix(entidade, ":foto") && tabelaEntidade(base) == "itens"
		if fotoItem {
			var atual time.Time
			var principal bool
			if err := tx.QueryRow(ctx, `SELECT updated_at, coalesce(foto_key = $2, false) FROM itens WHERE id = $1 FOR UPDATE`, eid, id.String()).Scan(&atual, &principal); err != nil {
				return err
			}
			if principal {
				if err := edicao.Conferir(versao, atual); err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `UPDATE itens SET foto_key = NULL WHERE id = $1 RETURNING updated_at`, eid).Scan(&atualizado); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM anexos WHERE id = $1`, id); err != nil {
			return err
		}
		if strings.HasSuffix(entidade, ":foto") && !fotoItem {
			if _, err := tx.Exec(ctx, `UPDATE `+tabelaEntidade(base)+` SET foto_key = NULL WHERE id = $1 AND foto_key = $2`, eid, id.String()); err != nil {
				return err
			}
		}
		chave = key
		return audit.Log(ctx, tx, base, eid, "anexo_removido", map[string]any{"arquivo": nome})
	})
	if err == nil {
		storage.Remover(ctx, st, chave, "cadastros.anexo.excluir")
	}
	return atualizado, err
}
