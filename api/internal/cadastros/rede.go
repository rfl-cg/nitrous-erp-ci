package cadastros

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// CRED-02: rede de clientes. A filial aponta para a matriz (pessoas.matriz_id) e as duas dividem o limite de crédito.
// O cálculo do crédito é um só (creditoDoCliente); este arquivo cuida do vínculo e do resumo mostrado na ficha.

// RedeClienteResumo é o resumo do limite compartilhado, mostrado na ficha de quem faz parte de uma rede.
type RedeClienteResumo struct {
	MatrizID     uuid.UUID `json:"matriz_id" doc:"Cliente matriz da rede (o próprio cliente, quando ele é a matriz)"`
	MatrizNome   string    `json:"matriz_nome"`
	Empresas     int       `json:"empresas" doc:"Quantos cadastros a rede tem, contando a matriz"`
	Limite       string    `json:"limite" doc:"Limite aplicado à rede; vazio: sem limite" sensivel:"credito"`
	LimiteDaRede bool      `json:"limite_da_rede" doc:"Verdadeiro quando este cliente não tem limite próprio e usa o da matriz"`
	EmUso        string    `json:"em_uso" doc:"O que a rede inteira ainda deve nas contas a receber" sensivel:"credito"`
	Comprometido string    `json:"comprometido" doc:"Vendas aprovadas da rede ainda sem financeiro" sensivel:"credito"`
}

// resumoRede monta o resumo a partir do mesmo cálculo de crédito; sem rede devolve nil.
func resumoRede(cr Credito, id uuid.UUID, nome string) *RedeClienteResumo {
	if cr.Rede == nil {
		return nil
	}
	r := &RedeClienteResumo{MatrizID: cr.Rede.MatrizID, MatrizNome: cr.Rede.MatrizNome, Empresas: cr.Rede.Empresas, LimiteDaRede: cr.Rede.LimiteDaRede,
		EmUso: cr.EmUso.StringFixed(2), Comprometido: cr.Comprometido.StringFixed(2)}
	if r.MatrizID == uuid.Nil { // o próprio cliente é a matriz
		r.MatrizID, r.MatrizNome = id, nome
	}
	if cr.Limite != nil {
		r.Limite = cr.Limite.StringFixed(2)
	}
	return r
}

// validarMatriz normaliza o vínculo com a matriz. id é o cliente que está sendo gravado (uuid.Nil na criação).
// Recusa matriz de outra empresa, que não seja cliente, a si mesmo e qualquer ciclo: a matriz não tem matriz e quem já é matriz não vira filial.
func validarMatriz(ctx context.Context, tx pgx.Tx, papel Papel, id uuid.UUID, in *PessoaInput) error {
	if papel != Cliente || in.MatrizID == nil {
		in.MatrizID = nil // sem matriz na entrada, nada muda
		return nil
	}
	v := strings.TrimSpace(*in.MatrizID)
	in.MatrizID = &v
	if v == "" {
		return nil
	}
	// Duas gravações ao mesmo tempo (A→B e B→A) passariam cada uma pela conferência: serializa os vínculos da empresa.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('matriz:' || app_tenant()::text, 0))`); err != nil {
		return err
	}
	campo := func(msg string) error { return apperr.Invalid(map[string]string{"matriz_id": msg}) }
	m, err := uuid.Parse(v)
	if err != nil {
		return campo("Matriz inválida.")
	}
	if m == id {
		return campo("O cliente não pode ser matriz de si mesmo.")
	}
	var matrizDaMatriz *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT matriz_id FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, m).Scan(&matrizDaMatriz)
	if err == pgx.ErrNoRows {
		return campo("Matriz não encontrada entre os clientes da empresa.")
	}
	if err != nil {
		return err
	}
	if matrizDaMatriz != nil {
		return campo("Esta matriz já é filial de outra: escolha a matriz da rede.")
	}
	if id != uuid.Nil {
		var temFiliais bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas WHERE matriz_id = $1 AND deleted_at IS NULL)`, id).Scan(&temFiliais); err != nil {
			return err
		}
		if temFiliais {
			return campo("Este cliente já é matriz de outras filiais: remova as filiais antes de vinculá-lo a uma matriz.")
		}
	}
	return nil
}

// comandoMatriz grava a matriz só quando a entrada a traz (omitido mantém a atual; vazio remove).
func comandoMatriz(id uuid.UUID, in PessoaInput) []comando {
	if in.MatrizID == nil {
		return nil
	}
	var v any
	if *in.MatrizID != "" {
		v = *in.MatrizID
	}
	return []comando{{`UPDATE pessoas SET matriz_id = $2::uuid WHERE id = $1`, []any{id, v}}}
}

// recusarExcluirMatriz impede apagar uma matriz que ainda tem filiais vivas (que não estejam sendo apagadas junto).
func recusarExcluirMatriz(ctx context.Context, tx pgx.Tx, papel Papel, ids []uuid.UUID) error {
	if papel != Cliente {
		return nil
	}
	var tem bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas WHERE matriz_id = ANY($1) AND deleted_at IS NULL AND NOT (id = ANY($1)))`, ids).Scan(&tem); err != nil {
		return err
	}
	if tem {
		return apperr.Invalid(map[string]string{"matriz_id": "Este cliente é matriz de uma rede com filiais. Desvincule as filiais da matriz antes de excluir."})
	}
	return nil
}
