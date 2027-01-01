package prospeccao

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/rotas"
)

const colunas = `p.id,p.loja_id,l.nome,p.nome,p.telefone,p.porte,p.ramo,p.cnpj,p.endereco,p.bairro,p.lat::float8,p.lng::float8,
	p.vendedor_id,coalesce(v.nome,''),p.cliente_id,p.rota_id,p.sem_interesse,p.visitado_em,p.criado_em,
	p.origem,p.email,p.cidade,p.uf,p.mensagem,p.consentimento_em,p.campos_extras`
const origem = ` FROM prospeccoes p JOIN lojas l ON l.id=p.loja_id LEFT JOIN funcionarios v ON v.id=p.vendedor_id`

func scan(r pgx.Row) (p Prospeccao, err error) {
	err = r.Scan(&p.ID, &p.LojaID, &p.Loja, &p.Nome, &p.Telefone, &p.Porte, &p.Ramo, &p.CNPJ, &p.Endereco, &p.Bairro, &p.Lat, &p.Lng,
		&p.VendedorID, &p.Vendedor, &p.ClienteID, &p.RotaID, &p.SemInteresse, &p.VisitadoEm, &p.CriadoEm,
		&p.Origem, &p.Email, &p.Cidade, &p.UF, &p.Mensagem, &p.ConsentimentoEm, &p.CamposExtras)
	if p.CamposExtras == nil {
		p.CamposExtras = map[string]any{}
	}
	return
}

func obter(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (Prospeccao, error) {
	q := `SELECT ` + colunas + origem + ` WHERE p.id=$1`
	if travar {
		q += ` FOR UPDATE OF p`
	}
	p, err := scan(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperr.NotFound("Cadastro de prospecção")
	}
	if err != nil {
		return p, err
	}
	// PERM-06: a prospecção de outra pessoa (escopo ligado pela empresa) não é encontrada, por qualquer caminho que a leia por id
	return p, acesso.ExigirRegistro(ctx, tx, acesso.DomProspeccao, acesso.OpVer, id, "Cadastro de prospecção")
}

const filtro = ` WHERE p.sem_interesse=$1 AND ($1 OR p.cliente_id IS NULL)
 AND ($2='' OR lower(p.bairro)=lower($2))
 AND (NOT $3 OR p.telefone='') AND (NOT $4 OR p.visitado_em IS NULL)
 AND (NOT $5 OR p.vendedor_id IS NULL)
 AND (NOT $6 OR v.user_id=$7 OR (p.vendedor_id IS NULL AND p.criado_por=$7))
 AND ($8='' OR concat_ws(' ',p.nome,p.endereco,p.telefone,p.bairro,p.email,p.cidade) ILIKE $9)
 AND ($10='' OR p.origem=$10)
 AND ($11::jsonb IS NULL OR p.campos_extras @> $11::jsonb)`

func proximas(ctx context.Context, tx pgx.Tx, ponto rotas.Ponto) ([]Prospeccao, error) {
	pred, err := acesso.Escopo(ctx, tx, acesso.DomProspeccao, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	cond, args := pred.AnexarA([]any{ponto.Lat}, "p")
	if cond != "" {
		cond = " AND " + cond
	}
	rows, err := tx.Query(ctx, `SELECT `+colunas+origem+` WHERE p.lat BETWEEN $1::float8-0.00046 AND $1::float8+0.00046`+cond, args...)
	if err != nil {
		return nil, err
	}
	candidatas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Prospeccao, error) { return scan(r) })
	out := []Prospeccao{}
	for _, p := range candidatas {
		if rotas.DistanciaM(ponto, rotas.Ponto{Lat: p.Lat, Lng: p.Lng}) <= 50 {
			out = append(out, p)
		}
	}
	return out, err
}

func evento(ctx context.Context, tx pgx.Tx, id, ator uuid.UUID, tipo, recado string) error {
	_, err := tx.Exec(ctx, `INSERT INTO prospeccao_eventos(prospeccao_id,ator_id,tipo,recado) VALUES($1,nullif($2::uuid,'00000000-0000-0000-0000-000000000000'),$3,$4)`, id, ator, tipo, recado)
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "prospeccao", id, tipo, nil)
}

// proximaRota prefere a próxima rota existente e, quando o vendedor ainda não
// tem agenda, cria a rota de hoje na primeira loja a que ele pode acessar.
func proximaRota(ctx context.Context, tx pgx.Tx, vendedor, lojaAtual uuid.UUID, hoje string, ator uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM rotas_visita WHERE vendedor_id=$1 AND data >= $2::date AND cancelada_em IS NULL
		ORDER BY data, (loja_id=$3) DESC, id LIMIT 1 FOR UPDATE`, vendedor, hoje, lojaAtual).Scan(&id)
	if err == nil {
		return &id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var loja uuid.UUID
	err = tx.QueryRow(ctx, `SELECT l.id FROM lojas l
		JOIN funcionarios f ON f.id=$1 JOIN user_lojas ul ON ul.user_id=f.user_id AND ul.loja_id=l.id
		ORDER BY (l.id=$2) DESC,l.id LIMIT 1`, vendedor, lojaAtual).Scan(&loja)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.InvalidMsg("O vendedor precisa ter acesso a uma loja para receber uma rota.")
	}
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO rotas_visita(loja_id,vendedor_id,data,nome,criada_por)
		VALUES($1,$2,$3::date,'Prospecção',$4)
		ON CONFLICT(tenant_id,loja_id,vendedor_id,data) WHERE cancelada_em IS NULL
		DO UPDATE SET nome=rotas_visita.nome RETURNING id`, loja, vendedor, hoje, ator).Scan(&id)
	return &id, err
}
