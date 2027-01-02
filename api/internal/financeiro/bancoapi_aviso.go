package financeiro

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"nitrous/api/internal/platform/token"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
)

// Aviso do banco (webhook) e rotinas de fundo da integração por API (F-20).
//
// Regra de ouro: o aviso só diz QUAL cobrança olhar. Quem confirma o pagamento é o banco, consultado de novo com as credenciais da
// empresa antes de qualquer baixa; um aviso forjado (mesmo com o endereço secreto vazado) não baixa nada.

const (
	maxItensAviso   = 100
	tamanhoMaxAviso = 1 << 20
)

// sistemaBancoAPI é o «usuário» das ações automáticas (aviso e rotina de fundo): enxerga a empresa toda, mas só chama este código.
func sistemaBancoAPI(tenant uuid.UUID, canal string) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: "Integração bancária (API)", Tipo: "sistema", Canal: canal, TodasLojas: true}
}

type itemAviso struct {
	Codigo   string `json:"codigoSolicitacao"`
	Situacao string `json:"situacao"`
	TxID     string `json:"txid"`
}

// ReceberAvisoBancoAPI processa um aviso. O endereço (empresa, conexão e segredo) é a única autenticação; qualquer falha nele
// responde igual («não encontrado»), sem dizer o que estava errado. Erro de infraestrutura devolve erro, para o banco repetir o aviso.
func (s *Service) ReceberAvisoBancoAPI(ctx context.Context, banco string, tenant, conexaoID uuid.UUID, token string, corpo []byte) error {
	naoEncontrado := apperr.NotFound("Aviso")
	if s.bancos == nil || s.bancos.cofre == nil || !bancoapi.Suportado(banco) {
		return naoEncontrado
	}
	// o segredo (HMAC) é conferido na memória, antes de abrir qualquer transação: endereço forjado não encosta no banco de dados
	rot, valido := s.bancos.tokenRotacao(tenant, conexaoID, token)
	if !valido {
		return naoEncontrado
	}
	ctx = authctx.With(ctx, sistemaBancoAPI(tenant, "webhook"))
	var c *conexaoRow
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { c, e = conexaoPorID(ctx, tx, conexaoID); return }); err != nil {
		return err
	}
	if c == nil || !c.Ativo || c.Banco != banco || c.TenantID != tenant || c.WebhookRotacao != rot {
		return naoEncontrado
	}
	var itens []itemAviso
	var pixes []itemAviso
	var lista []itemAviso
	if json.Unmarshal(corpo, &lista) == nil {
		itens = lista
	} else {
		var obj struct {
			itemAviso
			Pix []itemAviso `json:"pix"`
		}
		if err := json.Unmarshal(corpo, &obj); err != nil {
			return apperr.InvalidMsg("Aviso inválido.")
		}
		if obj.Codigo != "" || obj.TxID != "" {
			itens = []itemAviso{obj.itemAviso}
		}
		pixes = obj.Pix
	}
	if len(itens)+len(pixes) > maxItensAviso {
		return apperr.InvalidMsg("Aviso grande demais.")
	}
	var falha error
	for _, it := range itens {
		switch {
		case it.Codigo != "":
			falha = errors.Join(falha, s.avisoBoleto(ctx, c, it))
		case it.TxID != "":
			falha = errors.Join(falha, s.avisoPix(ctx, c, it))
		}
	}
	for _, it := range pixes {
		falha = errors.Join(falha, s.avisoPix(ctx, c, it))
	}
	return falha
}

func (s *Service) registrarEvento(ctx context.Context, c *conexaoRow, chave, tipo, resultado, msg string) {
	if len(chave) > 200 {
		chave = token.HashHex(chave)
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO banco_api_eventos (id, tenant_id, conexao_id, chave, tipo, resultado, mensagem) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, chave) DO NOTHING`, uuid.Must(uuid.NewV7()), c.ID, chave, tipo, resultado, msg)
		return e
	}); err != nil {
		slog.WarnContext(ctx, "banco api: registrar evento", "err", err)
	}
}

// repetido diz se o mesmo aviso (conexão, tipo, código e situação) já foi consultado nos últimos segundos. Fora do banco simulado
// (que não custa chamada), uma rajada de avisos iguais vira uma única consulta ao banco.
func (s *Service) repetido(c *conexaoRow, tipo, chave, situacao string) bool {
	if s.bancos.cfg.Simulado {
		return false
	}
	return s.bancos.avisos.jaVisto(c.ID.String()+"|"+tipo+"|"+chave+"|"+situacao, time.Now())
}

func (s *Service) avisoBoleto(ctx context.Context, c *conexaoRow, it itemAviso) error {
	if s.repetido(c, "boleto", it.Codigo, it.Situacao) {
		return nil
	}
	var id uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM boletos WHERE canal = 'api' AND api_codigo = $1 AND conta_bancaria_id = $2`, it.Codigo, c.ContaID).Scan(&id)
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			// o título pode existir no banco sem o Nitrous saber (emissão sem resposta que a conferência já deu como não registrada):
			// o banco diz o seuNumero e o boleto sem código é adotado, para o pagamento não se perder
			if adotado, errAdocao := s.adotarBoletoTardio(ctx, c, it.Codigo); errAdocao != nil {
				return errAdocao
			} else if adotado != uuid.Nil {
				if _, err := s.sincronizarBoletoAPI(ctx, adotado, false); err != nil {
					if _, ok := apperr.As(err); !ok {
						return err
					}
				}
				s.registrarEvento(ctx, c, "adotado:boleto:"+it.Codigo, "boleto", "conferencia", "Boleto que o banco registrou depois de uma emissão sem resposta: foi vinculado ao lançamento. Confira se não há boleto duplicado.")
				return nil
			}
			s.registrarEvento(ctx, c, "nf:boleto:"+it.Codigo, "boleto", "nao_encontrado", "Aviso de um boleto que o Nitrous não emitiu por esta conexão.")
			return nil
		}
		return err
	}
	res, err := s.sincronizarBoletoAPI(ctx, id, false)
	if err != nil {
		if _, ok := apperr.As(err); ok { // recusa do banco ou da regra: registra e não pede repetição
			s.registrarEvento(ctx, c, "erro:boleto:"+it.Codigo+":"+time.Now().Format("200601021504"), "boleto", "erro", mensagemDe(err))
			return nil
		}
		return err
	}
	switch res {
	case "baixado", "conferencia":
		s.registrarEvento(ctx, c, "boleto:"+it.Codigo+":pago", "boleto", res, "")
	case "":
		if it.Situacao == "RECEBIDO" {
			s.registrarEvento(ctx, c, "nc:boleto:"+it.Codigo, "boleto", "nao_confirmado", "O aviso dizia «recebido», mas o banco não confirmou ao ser consultado: nenhuma baixa foi registrada.")
		}
	}
	return nil
}

// adotarBoletoTardio consulta no banco o código desconhecido e, se o seuNumero for de um boleto desta conta ainda sem código
// (inclusive um já dado como «rejeitado» pela conferência), vincula o código a ele. Devolve o id adotado ou uuid.Nil.
func (s *Service) adotarBoletoTardio(ctx context.Context, c *conexaoRow, codigo string) (uuid.UUID, error) {
	_, banco, err := s.clienteDaConexao(c, "cobranca")
	if err != nil {
		return uuid.Nil, nil
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	cob, errBanco := banco.ConsultarCobranca(cx, codigo)
	if errBanco != nil {
		if bancoapi.ErroEhNaoEncontrado(errBanco) {
			return uuid.Nil, nil
		}
		return uuid.Nil, erroDoBanco(errBanco)
	}
	if len(cob.SeuNumero) < 8 { // o banco devolve só os últimos caracteres; um sufixo curto casaria com boleto alheio
		return uuid.Nil, nil
	}
	var id uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `UPDATE boletos SET api_codigo = $3, situacao = 'nao_enviado', motivo = '', updated_at = now()
			WHERE id = (SELECT id FROM boletos WHERE canal = 'api' AND conta_bancaria_id = $1 AND right(api_seu_numero, char_length($2)) = $2 AND api_codigo IS NULL AND situacao IN ('nao_enviado','pendente_confirmacao','rejeitado') LIMIT 1 FOR UPDATE)
			RETURNING id`, c.ContaID, cob.SeuNumero, codigo).Scan(&id)
		if e == pgx.ErrNoRows {
			id = uuid.Nil
			return nil
		}
		if e != nil {
			return e
		}
		return audit.Log(ctx, tx, "boleto", id, "api_adotado", map[string]any{"codigo": codigo, "tardio": true})
	})
	return id, err
}

func (s *Service) avisoPix(ctx context.Context, c *conexaoRow, it itemAviso) error {
	if s.repetido(c, "pix", it.TxID, it.Situacao) {
		return nil
	}
	var id uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM banco_api_pix WHERE txid = $1 AND conexao_id = $2`, it.TxID, c.ID).Scan(&id)
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			s.registrarEvento(ctx, c, "nf:pix:"+it.TxID, "pix", "nao_encontrado", "Aviso de um Pix que o Nitrous não cobrou por esta conexão.")
			return nil
		}
		return err
	}
	res, err := s.sincronizarPixAPI(ctx, id, false)
	if err != nil {
		if _, ok := apperr.As(err); ok {
			s.registrarEvento(ctx, c, "erro:pix:"+it.TxID+":"+time.Now().Format("200601021504"), "pix", "erro", mensagemDe(err))
			return nil
		}
		return err
	}
	if res == "baixado" || res == "conferencia" {
		s.registrarEvento(ctx, c, "pix:"+it.TxID+":pago", "pix", res, "")
	}
	return nil
}

// ---------- Rotinas de fundo ----------

const (
	intervaloBancosAPI = 10 * time.Minute
	atrasoBancosAPI    = 90 * time.Second
	lotePorConexao     = 40
	idadeExtratoDiario = 20 * time.Hour
)

// IniciarBancosAPI liga as rotinas: consulta de boletos e Pix em aberto (reserva para o aviso que não chegou) e o extrato diário.
func (s *Service) IniciarBancosAPI(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "bancos api: rodada", Monitor: observ.MonitorIntervalo("bancos-api", intervaloBancosAPI, 10, 30), AtrasoInicial: atrasoBancosAPI, Intervalo: intervaloBancosAPI}, func(ctx context.Context) error {
		return s.RodarBancosAPI(ctx)
	})
}

// RodarBancosAPI faz uma rodada em todas as empresas com conexão ativa. O papel nitrous_sys só descobre quais são (migration 0232);
// tudo o mais corre sob RLS, no contexto da empresa.
func (s *Service) RodarBancosAPI(ctx context.Context) error {
	if s.bancos == nil || s.bancos.cofre == nil {
		return nil
	}
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM banco_api_conexoes WHERE ativo`)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.RodarBancosAPIEmpresa(authctx.With(ctx, sistemaBancoAPI(id, "agendador"))); err != nil && primeiro == nil {
			slog.ErrorContext(ctx, "bancos api: empresa", "tenant", id, "err", err)
			primeiro = err
		}
	}
	return primeiro
}

// RodarBancosAPIEmpresa roda a empresa do contexto (testes e rota de apoio).
func (s *Service) RodarBancosAPIEmpresa(ctx context.Context) error {
	var conexoes []uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM banco_api_conexoes WHERE ativo ORDER BY id`)
		if err != nil {
			return err
		}
		conexoes, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, id := range conexoes {
		if err := s.rodarConexao(ctx, id); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

func (s *Service) rodarConexao(ctx context.Context, id uuid.UUID) error {
	var c *conexaoRow
	var boletos, pixes []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if c, err = conexaoPorID(ctx, tx, id); err != nil || c == nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM boletos WHERE canal = 'api' AND conta_bancaria_id = $1 AND api_codigo IS NOT NULL AND situacao IN ('nao_enviado','enviado','protestado','pendente_confirmacao')
			ORDER BY api_consultado_em NULLS FIRST LIMIT $2`, c.ContaID, lotePorConexao)
		if err != nil {
			return err
		}
		if boletos, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id FROM banco_api_pix WHERE conexao_id = $1 AND situacao = 'ativa' AND copia_e_cola <> '' AND pago_em IS NULL ORDER BY updated_at LIMIT $2`, c.ID, lotePorConexao)
		if err != nil {
			return err
		}
		pixes, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil || c == nil {
		return err
	}
	var primeiro error
	if c.UsaCobranca { // antes de consultar: boletos que ficaram sem código (emissão sem resposta ou queda no meio) são conferidos pelo seuNumero
		if err := s.reconciliarBoletosAPI(ctx, c.ContaID, uuid.Nil); err != nil {
			primeiro = err
		}
	}
	guarda := func(err error) bool { // true = parar esta conexão (limite de chamadas, credencial recusada ou banco fora do ar)
		if err == nil {
			return false
		}
		if primeiro == nil {
			primeiro = err
		}
		e, ok := apperr.As(err)
		return ok && e.Code == "banco_parar"
	}
	if c.UsaCobranca {
		for _, b := range boletos {
			if _, err := s.sincronizarBoletoAPI(ctx, b, false); guarda(err) {
				break
			}
		}
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE banco_api_conexoes SET cobranca_sync_em = now() WHERE id = $1`, c.ID)
			return e
		})
	}
	if c.UsaPix {
		for _, p := range pixes {
			if _, err := s.sincronizarPixAPI(ctx, p, false); guarda(err) {
				break
			}
		}
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE banco_api_pix SET situacao = 'expirada', updated_at = now() WHERE conexao_id = $1 AND situacao = 'ativa' AND pago_em IS NULL AND expira_em < now() - interval '1 day'`, c.ID)
			return e
		})
	}
	if c.UsaExtrato && (c.ExtratoSyncEm == nil || time.Since(*c.ExtratoSyncEm) > idadeExtratoDiario) {
		if _, err := s.sincronizarExtrato(ctx, c.ContaID, 0); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// ---------- Eventos recentes (para a tela da conexão) ----------

type BancoAPIEvento struct {
	ID        uuid.UUID `json:"id"`
	Tipo      string    `json:"tipo" enum:"boleto,pix"`
	Resultado string    `json:"resultado" enum:"baixado,conferencia,ignorado,nao_confirmado,nao_encontrado,erro"`
	Mensagem  string    `json:"mensagem"`
	Em        time.Time `json:"em"`
}

// EventosBancoAPI lista os últimos avisos que mereceram atenção (baixas feitas, conferências pendentes, avisos que o banco não confirmou).
func (s *Service) EventosBancoAPI(ctx context.Context, contaID uuid.UUID) ([]BancoAPIEvento, error) {
	if err := perms.Require(ctx, permBancoAPIVer); err != nil {
		return nil, err
	}
	out := []BancoAPIEvento{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterConta(ctx, tx, contaID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT e.id, e.tipo, e.resultado, e.mensagem, e.created_at FROM banco_api_eventos e JOIN banco_api_conexoes k ON k.id = e.conexao_id
			WHERE k.conta_bancaria_id = $1 ORDER BY e.created_at DESC LIMIT 30`, contaID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (BancoAPIEvento, error) {
			var e BancoAPIEvento
			err := r.Scan(&e.ID, &e.Tipo, &e.Resultado, &e.Mensagem, &e.Em)
			return e, err
		})
		return err
	})
	if out == nil {
		out = []BancoAPIEvento{}
	}
	return out, err
}
