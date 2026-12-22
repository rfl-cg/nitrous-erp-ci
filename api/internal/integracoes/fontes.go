package integracoes

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// resumo é o estado de uma conexão, lido de onde ela mora. O Mercado Livre (mkt_contas) e o Banco Inter (banco_api_conexoes)
// entram aqui por LEITURA: a Central não altera tabela, rota nem permissão deles.
type resumo struct {
	ID         uuid.UUID
	Apelido    string
	Estado     string // conectada | reconectar | erro
	Ambiente   string
	UltimaSync *time.Time
	Erro       string // por que está com erro (texto para a pessoa)
	Atencao    string // aviso sem erro (certificado perto de vencer)
	Validade   *time.Time
	Manual     bool           // pode ser testada e desconectada pela Central (conexão genérica)
	Config     map[string]any // configuração da conexão genérica (nunca credencial)
}

func (r resumo) comErro() bool { return r.Estado == "reconectar" || r.Estado == "erro" }

// lojasVistas são as lojas da pessoa, resolvidas uma vez por consulta (perms.Restrito).
type lojasVistas struct {
	ids      []uuid.UUID
	restrito bool
}

func lerLojasVistas(ctx context.Context, tx pgx.Tx) (v lojasVistas, err error) {
	v.ids, v.restrito, err = perms.Restrito(ctx, tx)
	return
}

// lerCanais lê as contas do canal (ml) das lojas a que a pessoa tem acesso.
func lerCanais(ctx context.Context, tx pgx.Tx, canal string, v lojasVistas) ([]resumo, error) {
	q, args := `SELECT id, apelido, situacao, ultima_sync_em, erro_msg FROM mkt_contas WHERE canal = $1 AND situacao <> 'desconectada'`, []any{canal}
	if v.restrito {
		q, args = q+` AND loja_id = ANY($2)`, append(args, v.ids)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY apelido, created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []resumo
	for rows.Next() {
		var r resumo
		var situacao, msg string
		if err := rows.Scan(&r.ID, &r.Apelido, &situacao, &r.UltimaSync, &msg); err != nil {
			return nil, err
		}
		r.Estado, r.Ambiente = situacao, "producao"
		if r.Apelido == "" {
			r.Apelido = "Conta"
		}
		if r.comErro() {
			r.Erro = msg
			if r.Erro == "" {
				r.Erro = "Autorização revogada: reconecte a conta."
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// lerBancos lê as conexões por API de um banco (código de 3 dígitos). Estado: com erro quando o último teste falhou ou o
// certificado venceu; com aviso quando o certificado vence em até 30 dias.
func lerBancos(ctx context.Context, tx pgx.Tx, banco string, agora time.Time, v lojasVistas) ([]resumo, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, b.nome, c.ambiente, c.teste_ok, c.teste_erro, c.cert_validade,
		greatest(c.extrato_sync_em, c.cobranca_sync_em, c.teste_em)
		FROM banco_api_conexoes c JOIN contas_bancarias b ON b.id = c.conta_bancaria_id
		WHERE c.banco = $1 AND c.ativo AND (NOT $2::boolean OR EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = b.id AND x.loja_id = ANY($3)))
		ORDER BY b.nome`, banco, v.restrito, v.ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []resumo
	for rows.Next() {
		var r resumo
		var testeOK *bool
		var testeErro string
		if err := rows.Scan(&r.ID, &r.Apelido, &r.Ambiente, &testeOK, &testeErro, &r.Validade, &r.UltimaSync); err != nil {
			return nil, err
		}
		estadoDoBanco(&r, testeOK, testeErro, agora)
		out = append(out, r)
	}
	return out, rows.Err()
}

// estadoDoBanco decide o estado de uma conexão de banco: certificado vencido, teste recusado ou certificado a vencer, nesta
// ordem. A validade é a mesma conta do A1 fiscal (DUP-267).
func estadoDoBanco(r *resumo, testeOK *bool, testeErro string, agora time.Time) {
	var situacao string
	var dias int
	if r.Validade != nil {
		situacao, dias = fiscal.SituacaoDoCertificado(*r.Validade, agora)
	}
	r.Estado = "conectada"
	switch {
	case situacao == "vencido":
		r.Estado, r.Erro = "erro", "O certificado venceu: renove no portal do banco."
	case testeOK != nil && !*testeOK:
		r.Estado, r.Erro = "erro", "O banco recusou o último teste."
		if testeErro != "" {
			r.Erro = testeErro
		}
	case situacao == "vencendo":
		r.Atencao = "Certificado vence em " + diasTexto(dias)
	}
}

func diasTexto(n int) string { return texto.Plural(n, "dia", "dias") }

// lerAutomacao lê os webhooks criados pela plataforma (zapier, make ou n8n) pelas rotas de assinatura. Somente leitura: criar,
// testar e cancelar são do módulo de webhooks. Pausado ou desligado pelo sistema aparece como erro.
func lerAutomacao(ctx context.Context, tx pgx.Tx, origem string) ([]resumo, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome, ultimo_sucesso_em, ativo, desligado_auto_em IS NOT NULL, coalesce(desligado_motivo, ''), falhas_seguidas
		FROM webhooks WHERE origem = $1 ORDER BY nome, criado_em`, origem)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []resumo
	for rows.Next() {
		var r resumo
		var ativo, desligado bool
		var motivo string
		var falhas int
		if err := rows.Scan(&r.ID, &r.Apelido, &r.UltimaSync, &ativo, &desligado, &motivo, &falhas); err != nil {
			return nil, err
		}
		r.Estado, r.Ambiente = "conectada", "producao"
		switch {
		case desligado:
			r.Estado, r.Erro = "erro", "O Nitrous desligou esta assinatura depois de muitas falhas. "+motivo
		case !ativo:
			r.Estado, r.Erro = "erro", "Assinatura pausada: religue em Configurações › Webhooks."
		case falhas > 0:
			r.Atencao = "A última entrega falhou: confira o histórico em Configurações › Webhooks."
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// lerGenericas lê as conexões do provedor nas tabelas integracoes_*.
func lerGenericas(ctx context.Context, tx pgx.Tx, provedor string, v lojasVistas) ([]resumo, error) {
	rows, err := tx.Query(ctx, `SELECT id, apelido, estado, ambiente, ultima_sync_em, erro_msg, config
		FROM integracoes_conexoes WHERE provedor = $1 AND estado <> 'desconectada' AND (loja_id IS NULL OR NOT $2::boolean OR loja_id = ANY($3))
		ORDER BY apelido, created_at`, provedor, v.restrito, v.ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []resumo
	for rows.Next() {
		var r resumo
		var cfg []byte
		if err := rows.Scan(&r.ID, &r.Apelido, &r.Estado, &r.Ambiente, &r.UltimaSync, &r.Erro, &cfg); err != nil {
			return nil, err
		}
		// ROB-72: a Central só mostra a configuração (nada é regravado a partir dela): configuração quebrada vai para o log e a conexão
		// aparece sem ela, para a pessoa conseguir abrir a tela e reconectar.
		db.DecodificarJSONOuVazio(ctx, cfg, &r.Config, "integracoes_conexoes.config")
		r.Manual = true
		if r.Apelido == "" {
			r.Apelido = "Conexão"
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// resumosDe junta a fonte certa do provedor.
func resumosDe(ctx context.Context, tx pgx.Tx, m metadado, agora time.Time, v lojasVistas) ([]resumo, error) {
	switch m.Fonte {
	case FonteCanais:
		return lerCanais(ctx, tx, m.ProvedorCanal, v)
	case FonteBancos:
		return lerBancos(ctx, tx, m.BancoCodigo, agora, v)
	case FonteAutomacao:
		return lerAutomacao(ctx, tx, m.ID)
	case FonteGenerica:
		return lerGenericas(ctx, tx, m.ID, v)
	}
	return nil, nil
}
