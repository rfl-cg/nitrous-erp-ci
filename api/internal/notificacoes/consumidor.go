package notificacoes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/retencao"
	pt "nitrous/api/internal/platform/texto"
)

// Nome do consumidor do sino no despachante de eventos.
const Nome = "sino"

// Consumidor é o canal «sino do ERP»: para cada evento que vira aviso, grava uma notificação por usuário que pode vê-la
// (permissão do aviso e acesso à loja do fato), respeitando as preferências. Entrega «pelo menos uma vez», aviso uma
// vez só: (usuário, evento) é único e o INSERT ignora o que já existe.
type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

// Expurgar apaga os avisos com mais de DiasGuarda dias, entre empresas (roda pelo registro único de retenção).
func (c *Consumidor) Expurgar(ctx context.Context) error {
	_, err := c.expurgar(ctx)
	return err
}

func (c *Consumidor) expurgar(ctx context.Context) (int64, error) {
	corte := time.Now().AddDate(0, 0, -DiasGuarda)
	return retencao.EmLotes(ctx, c.s.db, retencao.LotePadrao, func(ctx context.Context, tx pgx.Tx, lote int) (int64, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM notificacoes WHERE id IN (SELECT id FROM notificacoes WHERE ocorrida_em < $1 LIMIT $2)`, corte, lote)
		return tag.RowsAffected(), err
	})
}

// RotinaRetencao é a rotina dos avisos do sino no registro único (platform/retencao).
func (c *Consumidor) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{Nome: "notificacoes", Tabelas: []string{"notificacoes"}, Intervalo: time.Hour, Atraso: time.Minute,
		Regra:    fmt.Sprintf("avisos do sino com mais de %d dias", DiasGuarda),
		Executar: c.expurgar}
}

func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if !temAviso(e.Tipo) {
		return nil
	}
	var carga map[string]any
	if err := json.Unmarshal(e.Carga, &carga); err != nil {
		return nil // carga que não é nossa: tentar de novo não resolve
	}
	return c.s.avisar(authctx.With(ctx, authctx.Principal{TenantID: e.TenantID, Nome: "Sino", Tipo: "sistema", Canal: "agendador"}), e, carga)
}

func temAviso(tipo string) bool {
	switch tipo {
	case eventos.PacoteContadorPronto, eventos.PacoteContadorFalhou, eventos.ExportacaoEmpresaPronta, eventos.ExportacaoEmpresaFalhou, eventos.PromocaoEmailPausada, eventos.NotaRejeitada, eventos.NotaDenegada, eventos.CertificadoVencendo, eventos.TesteTerminando, eventos.NotaCompraRecebida,
		eventos.MensalidadeAVencer, eventos.MensalidadeVencida, eventos.MensalidadePaga, eventos.MensalidadeAcessoRestrito, eventos.MensalidadeReativada,
		eventos.LancamentoVencendo, eventos.LancamentoVencido, eventos.BoletoPago, eventos.EstoqueAbaixoDoMinimo, eventos.ContagemCiclicaSugerida, eventos.CompraAtrasada, eventos.ChequeBomPara, eventos.ValeVencendo,
		eventos.DevolucaoCriada, eventos.PropostaVista, eventos.AprovacaoSolicitada, eventos.AprovacaoAprovada, eventos.AprovacaoRejeitada,
		eventos.McpPedidoSolicitado, eventos.McpPedidoAprovado, eventos.McpPedidoRejeitado, eventos.McpPedidoExpirado, eventos.McpPedidoFalhou, eventos.SegurancaAlerta, eventos.CanalPerguntaNova, eventos.CanalPrivacidadeDados, eventos.OrcamentoParado, eventos.EntradaXMLRecebida, eventos.SatisfacaoNotaBaixa, eventos.PedidoParado, eventos.MetaEmRisco, eventos.CreditoEstourado, eventos.LoteVencendo, eventos.LoteVencido, eventos.CustoSubiu, eventos.WebhookDesligado, eventos.IntegracaoReconectar:
		return true
	}
	return false
}

// pronto é um aviso montado a partir de um evento, antes de escolher quem o recebe.
type pronto struct {
	aviso       string
	categoria   string // vazio: a do catálogo
	importancia string // vazio: a do catálogo
	titulo      string
	texto       string
	link        string
	loja        *uuid.UUID
	perm        string      // permissão exata do fato (vazio: a do catálogo)
	so          []uuid.UUID // só estas pessoas (vazio: quem tem a permissão)
	menos       uuid.UUID   // quem não recebe (ex.: quem pediu a aprovação)
	todasLojas  bool        // só quem alcança todas as lojas (o que é da empresa toda, como os webhooks)
	semCusto    string      // custo-58: o texto de quem tem o campo «custo» oculto (vazio: o fato não leva custo)
}

// AvisoGerado é um aviso recém-criado para uma pessoa; quem se registra em AposAvisar (o espelho do Telegram) recebe a lista depois
// de gravada. Alvo é o id do documento do fato (o pedido de aprovação, por exemplo), quando houver.
type AvisoGerado struct {
	TenantID    uuid.UUID
	UserID      uuid.UUID
	EventoID    uuid.UUID
	Tipo        string // tipo do evento (eventos.*)
	Aviso       string // tipo de aviso (AprovacaoPedida, McpPedida...)
	Categoria   string
	Importancia string
	Titulo      string
	Texto       string
	Link        string
	LojaID      *uuid.UUID
	Alvo        uuid.UUID
}

// AposAvisar registra quem é chamado, fora da transação e depois de gravar os avisos. Falha de quem espelha nunca desfaz nem repete o
// aviso do sino: o retorno é só para log. O consumidor entrega «pelo menos uma vez», então quem usa deve ser idempotente por (EventoID, UserID).
func (s *Service) AposAvisar(f func(ctx context.Context, avisos []AvisoGerado) error) { s.apos = f }

func (s *Service) avisar(ctx context.Context, e eventos.EventoSistema, c map[string]any) error {
	var gerados []AvisoGerado
	var p pronto
	var grupos []grupoDeAviso
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		gerados, grupos = nil, nil
		var ok bool
		var err error
		p, ok, err = montar(ctx, tx, e, c)
		if err != nil || !ok {
			return err
		}
		a, _ := aviso(p.aviso)
		if p.categoria == "" {
			p.categoria = a.Categoria
		}
		if p.importancia == "" {
			p.importancia = a.Importancia
		}
		if p.perm == "" {
			p.perm = a.Permissao
		}
		quem, err := destinatarios(ctx, tx, p, a)
		if err != nil || len(quem) == 0 {
			return err
		}
		porTexto, err := separarPorCusto(ctx, tx, e.TenantID, quem, p)
		if err != nil {
			return err
		}
		for _, g := range porTexto {
			gravados, err := GravarAvisosLoteTx(ctx, tx, g.quem, NovoAviso{EventoID: e.ID, Tipo: p.aviso, Titulo: p.titulo, Texto: g.texto, Link: p.link,
				LojaID: p.loja, Quando: e.OcorridoEm, Categoria: p.categoria, Importancia: p.importancia})
			if err != nil {
				return err
			}
			novos := []uuid.UUID{}
			for _, u := range gravados { // só os avisos de fato gravados (o evento repetido não duplica) vão para o push e para o espelho
				gerados = append(gerados, AvisoGerado{TenantID: e.TenantID, UserID: u, EventoID: e.ID, Tipo: e.Tipo, Aviso: p.aviso, Categoria: p.categoria, Importancia: p.importancia,
					Titulo: pt.Reticencias(p.titulo, maxTitulo), Texto: pt.Reticencias(g.texto, maxTexto), Link: p.link, LojaID: p.loja, Alvo: e.AgregadoID})
				novos = append(novos, u)
			}
			if len(novos) > 0 {
				grupos = append(grupos, grupoDeAviso{novos, g.texto})
			}
		}
		return nil
	})
	if err != nil || len(gerados) == 0 {
		return err
	}
	// Push e espelho só depois de o aviso estar gravado; falha de quem empurra ou espelha nunca desfaz nem repete o aviso do sino.
	for _, g := range grupos {
		s.empurrar(ctx, g.quem, Empurrao{Categoria: p.categoria, Titulo: p.titulo, Texto: g.texto, Link: p.link, Tag: e.ID.String(), Urgencia: urgenciaDe(p.importancia)})
		doGrupo := p
		doGrupo.texto = g.texto
		s.espelharWhatsApp(ctx, doGrupo, slices.DeleteFunc(slices.Clone(gerados), func(a AvisoGerado) bool { return !slices.Contains(g.quem, a.UserID) }))
	}
	if s.apos != nil {
		if err := s.apos(ctx, gerados); err != nil {
			slog.WarnContext(ctx, "notificacoes: o espelho dos avisos falhou", "erro", err.Error())
		}
	}
	return nil
}

// grupoDeAviso é quem recebe o mesmo texto.
type grupoDeAviso struct {
	quem  []uuid.UUID
	texto string
}

// separarPorCusto divide os destinatários de um fato que cita custo: quem não o vê recebe o texto sem a quantia.
func separarPorCusto(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, quem []uuid.UUID, p pronto) ([]grupoDeAviso, error) {
	if p.semCusto == "" {
		return []grupoDeAviso{{quem, p.texto}}, nil
	}
	ocultos, err := acesso.SemCusto(ctx, tx, tenant, quem)
	if err != nil {
		return nil, err
	}
	com, sem := grupoDeAviso{texto: p.texto}, grupoDeAviso{texto: p.semCusto}
	for _, u := range quem {
		if ocultos[u] {
			sem.quem = append(sem.quem, u)
		} else {
			com.quem = append(com.quem, u)
		}
	}
	return slices.DeleteFunc([]grupoDeAviso{com, sem}, func(g grupoDeAviso) bool { return len(g.quem) == 0 }), nil
}

// destinatarios escolhe, entre os usuários ativos da empresa, quem recebe: o acesso de hoje libera o fato (ação e campo), acessa a loja
// (quem tem «*» acessa todas) e não desligou este aviso no sino (os críticos não se desligam).
func destinatarios(ctx context.Context, tx pgx.Tx, p pronto, a TipoAviso) ([]uuid.UUID, error) {
	var so []uuid.UUID // nil = a empresa toda
	if len(p.so) > 0 {
		so = p.so
	}
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE ativo AND ($1::uuid[] IS NULL OR id = ANY($1))`, so)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	// o acesso de hoje de cada pessoa (camadas e negações), numa consulta só para todas
	cands, err := acesso.PrincipaisDasPessoas(ctx, tx, authctx.Atual(ctx).TenantID, ids)
	if err != nil {
		return nil, err
	}
	var naLoja map[uuid.UUID]bool
	if p.loja != nil {
		rows, err := tx.Query(ctx, `SELECT user_id FROM user_lojas WHERE loja_id = $1`, *p.loja)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, err
		}
		naLoja = make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			naLoja[id] = true
		}
	}
	// semAlguma: quem não alcança alguma loja da empresa (mesma regra de perms.FaltaAlgumaLoja).
	semAlguma := map[uuid.UUID]bool{}
	if p.todasLojas {
		rows, err := tx.Query(ctx, `SELECT DISTINCT u.id FROM users u CROSS JOIN lojas l
			WHERE NOT EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = l.id)`)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			semAlguma[id] = true
		}
	}
	// desligou: quem desligou o aviso no sino. Os tipos que vêm desligados (padraoDesligado) só chegam a quem os ligou.
	desligou := map[uuid.UUID]bool{}
	if !a.Critico {
		rows, err := tx.Query(ctx, `SELECT user_id, sino FROM notificacao_preferencias WHERE aviso = $1`, p.aviso)
		if err != nil {
			return nil, err
		}
		type escolha struct {
			id   uuid.UUID
			sino bool
		}
		escolhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (escolha, error) {
			var e escolha
			return e, r.Scan(&e.id, &e.sino)
		})
		if err != nil {
			return nil, err
		}
		ligou := map[uuid.UUID]bool{}
		for _, e := range escolhas {
			ligou[e.id], desligou[e.id] = e.sino, !e.sino
		}
		if !sinoPadrao(p.aviso) {
			for _, c := range cands {
				desligou[c.UserID] = !ligou[c.UserID]
			}
		}
	}
	var out []uuid.UUID
	for _, pr := range cands {
		id := pr.UserID
		switch {
		case id == p.menos, desligou[id]:
		case p.loja != nil && !pr.Can("*") && !naLoja[id]:
		case semAlguma[id] && !pr.Can("*"):
		default:
			ok, err := alcanca(ctx, tx, pr, p.aviso, p.perm)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// ---------- Montagem do texto de cada tipo de evento ----------

func montar(ctx context.Context, tx pgx.Tx, e eventos.EventoSistema, c map[string]any) (pronto, bool, error) {
	loja := e.LojaID
	if loja == nil {
		loja = uuidDe(c, "loja_id")
	}
	p := pronto{loja: loja}
	switch e.Tipo {
	case eventos.PacoteContadorPronto, eventos.PacoteContadorFalhou:
		p.aviso, p.link = PacoteContador, "/fiscal/nfe"
		if u := uuidDe(c, "user_id"); u != nil {
			p.so = []uuid.UUID{*u}
		}
		if e.Tipo == eventos.PacoteContadorPronto {
			p.titulo, p.importancia = "Pacote do contador pronto: "+txt(c, "titulo"), ImpInfo
			p.texto = "Abra «Pacote do contador» no Fiscal para baixar " + txt(c, "detalhe") + "."
		} else {
			p.titulo = "Falha no pacote do contador: " + txt(c, "titulo")
			p.texto = txt(c, "detalhe")
			if automatico, _ := c["automatico"].(bool); automatico {
				p.so = nil // o envio automático não tem quem pediu: avisa quem tem a permissão
			}
		}
	case eventos.ExportacaoEmpresaPronta, eventos.ExportacaoEmpresaFalhou:
		p.aviso, p.link = ExportacaoEmpresa, "/configuracoes/seguranca"
		if u := uuidDe(c, "user_id"); u != nil {
			p.so = []uuid.UUID{*u}
		}
		if e.Tipo == eventos.ExportacaoEmpresaPronta {
			p.titulo, p.importancia = "Exportação dos dados da empresa pronta", ImpAtencao
			p.texto = "O arquivo ZIP fica disponível por 7 dias: baixe em Configurações › Segurança › Exportar os dados da empresa. " + txt(c, "detalhe")
		} else {
			p.titulo = "A exportação dos dados da empresa não foi gerada"
			p.texto = txt(c, "detalhe")
		}
	case eventos.WebhookDesligado:
		// Só o nome e o motivo (texto fixo do sistema): o endereço do webhook pode levar um token e nunca entra no aviso.
		p.aviso, p.loja, p.todasLojas = WebhookDesligado, nil, true
		p.link = "/configuracoes/webhooks/" + e.AgregadoID.String()
		p.titulo = "Webhook desativado: " + txt(c, "nome")
		p.texto = "Motivo: " + txt(c, "motivo") + " As entregas pendentes foram canceladas. Abra o webhook para reativá-lo e reenviar."
	case eventos.IntegracaoReconectar:
		p.aviso, p.perm, p.link = IntegracaoReconectar, "integracoes.configurar", "/configuracoes/integracoes"
		if txt(c, "origem") == "canal" {
			p.perm, p.link = "canais.configurar", "/canais"
		}
		p.titulo = "Conecte novamente: " + txt(c, "nome")
		p.texto = "O serviço recusou o acesso da conta e a integração foi interrompida. Abra a tela e conecte a conta novamente."
	case eventos.PromocaoEmailPausada:
		p.aviso = PromocaoPausada
		p.titulo = "Promoção pausada: " + txt(c, "nome")
		p.texto = txt(c, "motivo")
		p.link = "/marketing/promocoes"
	case eventos.NotaRejeitada, eventos.NotaDenegada:
		modelo, base, perm := "NF-e", "/fiscal/nfe/", "fiscal.notas.ver"
		switch txt(c, "tipo") {
		case "nfce":
			modelo, base = "NFC-e", "/fiscal/nfce/"
		case "nfse":
			modelo, base, perm = "NFS-e", "/fiscal/nfse/", "fiscal.nfse.ver"
		}
		num := ""
		if n := inteiro(c, "numero"); n > 0 {
			num = " " + br.MilharInt(n)
		}
		quem := "rejeitada pela SEFAZ"
		if modelo == "NFS-e" {
			quem = "rejeitada"
		}
		if e.Tipo == eventos.NotaDenegada {
			quem = "denegada"
		}
		p.aviso, p.perm = NotaRejeitada, perm
		p.titulo = fmt.Sprintf("%s%s %s", modelo, num, quem)
		p.texto = txt(c, "motivo")
		if p.texto == "" {
			p.texto = "Abra a nota para ver o motivo e corrigir."
		}
		p.link = base + e.AgregadoID.String()
	case eventos.TesteTerminando:
		dias := inteiro(c, "dias")
		p.aviso, p.link, p.loja = TesteTerminando, "/plano", nil // é da empresa, não de uma loja: todo administrador recebe
		if dias <= 0 {
			p.titulo = "O período de teste terminou"
			p.texto = "A empresa está em modo somente consulta; seus dados estão armazenados. Fale com o suporte do Nitrous para escolher um plano."
		} else {
			p.titulo = "O período de teste termina " + emDias(dias)
			p.texto = "Termina em " + br.DataBR(txt(c, "teste_ate")) + ". Depois disso a empresa fica somente para consulta. Fale com o suporte do Nitrous para escolher um plano."
		}
	case eventos.MensalidadeAVencer, eventos.MensalidadeVencida, eventos.MensalidadePaga, eventos.MensalidadeAcessoRestrito, eventos.MensalidadeReativada:
		p.aviso, p.link, p.loja = Mensalidade, "/plano", nil // é da empresa: quem administra a empresa recebe
		p.titulo, p.texto = textosDaMensalidade(e.Tipo, txt(c, "valor"), txt(c, "vencimento"), txt(c, "motivo"))
	case eventos.CertificadoVencendo:
		dias := inteiro(c, "dias")
		nome, err := nomeLoja(ctx, tx, num.ValOu(loja, e.AgregadoID))
		if err != nil {
			return p, false, err
		}
		p.aviso, p.loja = CertificadoVence, num.Ptr(num.ValOu(loja, e.AgregadoID))
		p.titulo = fmt.Sprintf("Certificado digital de %s vence %s", nome, emDias(dias))
		p.texto = "Válido até " + br.DataBR(txt(c, "valido_ate")) + ". Envie o novo arquivo antes disso."
		p.link = "/fiscal/auxiliares"
	case eventos.NotaCompraRecebida:
		chave := txt(c, "chave")
		if len(chave) > 4 {
			chave = "…" + chave[len(chave)-4:]
		}
		p.aviso = NotaCompraRecebida
		p.titulo = "Nova nota de compra recebida"
		p.texto = "Chave final " + chave + ". Falta lançar a entrada."
		p.link = "/fiscal/notas-compras"
	case eventos.LancamentoVencendo, eventos.LancamentoVencido:
		pagar := txt(c, "tipo") != "receber"
		rot, base, perm := "a pagar", "/financeiro/contas-a-pagar/", "financeiro.pagar.ver"
		if !pagar {
			rot, base, perm = "a receber", "/financeiro/contas-a-receber/", "financeiro.receber.ver"
		}
		dias := inteiro(c, "dias")
		p.perm = perm
		p.link = base + e.AgregadoID.String()
		p.texto = "R$ " + br.Moeda(txt(c, "valor")) + ", vencimento " + br.DataBR(txt(c, "vencimento")) + "."
		if e.Tipo == eventos.LancamentoVencendo {
			p.aviso = ContaVencendo
			p.titulo = fmt.Sprintf("Conta %s nº %d vence %s", rot, inteiro(c, "numero"), emDias(dias))
		} else {
			p.aviso = ContaVencida
			atraso := -dias
			if atraso < 1 {
				atraso = 1
			}
			p.titulo = fmt.Sprintf("Conta %s nº %d venceu há %s", rot, inteiro(c, "numero"), pt.Plural(atraso, "dia", "dias"))
		}
	case eventos.OrcamentoParado:
		return montarOrcamentoParado(ctx, tx, e, c, p)
	case eventos.ChequeBomPara:
		p.aviso, p.perm = ChequeBomPara, "financeiro.cheques.ver"
		p.titulo = "Cheque nº " + txt(c, "numero") + " pode ser depositado hoje"
		p.texto = txt(c, "emitente") + ", R$ " + br.Moeda(txt(c, "valor")) + ", bom para " + br.DataBR(txt(c, "bom_para")) + "."
		p.link = "/financeiro/cheques?cheque=" + e.AgregadoID.String()
	case eventos.ValeVencendo:
		n := inteiro(c, "quantidade")
		p.aviso = ValeVencendo
		p.titulo = pt.Plural(n, "vale-compra vence", "vales-compra vencem") + fmt.Sprintf(" em até %d dias", inteiro(c, "dias"))
		p.texto = "Saldo de R$ " + br.Moeda(txt(c, "saldo")) + "; o primeiro vence em " + br.DataBR(txt(c, "primeira_validade")) + ". Prorrogue em Vale-compras, se necessário."
		p.link = "/vendas/vale-compras"
	case eventos.BoletoPago:
		p.aviso = BoletoPago
		p.titulo = "Boleto pago"
		p.texto = "Retorno bancário liquidou R$ " + br.Moeda(txt(c, "valor_pago")) + "."
		p.link = "/financeiro/boletos"
	case eventos.EstoqueAbaixoDoMinimo:
		nome, achou, err := db.NomeDeComExcluidos(ctx, tx, "itens", e.AgregadoID)
		if err != nil {
			return p, false, err
		}
		if !achou {
			return p, false, nil // produto apagado depois do evento
		}
		lj, err := nomeLoja(ctx, tx, num.ValOu(loja, uuid.Nil))
		if err != nil {
			return p, false, err
		}
		p.aviso = EstoqueMinimo
		p.titulo = "Abaixo do mínimo: " + nome
		p.texto = fmt.Sprintf("Saldo %s contra mínimo de %s na %s.", br.Quantidade(txt(c, "saldo")), br.Quantidade(txt(c, "minimo")), lj)
		p.link = "/itens/produtos/" + e.AgregadoID.String()
	case eventos.ContagemCiclicaSugerida:
		lj, err := nomeLoja(ctx, tx, num.ValOu(loja, e.AgregadoID))
		if err != nil {
			return p, false, err
		}
		p.aviso, p.loja = ContagemCiclica, num.Ptr(num.ValOu(loja, e.AgregadoID))
		p.titulo = "Contagem cíclica sugerida para a semana"
		p.texto = "Há uma rodada pequena de produtos para contar na " + lj + ". Abra a sugestão e aceite para gerar a contagem."
		p.link = "/estoque/contagens"
	case eventos.CompraAtrasada:
		dias := inteiro(c, "dias")
		p.aviso = CompraAtrasada
		p.titulo = fmt.Sprintf("Compra nº %d do fornecedor %s está %s atrasada", inteiro(c, "numero"), txt(c, "fornecedor_nome"), pt.Plural(dias, "dia", "dias"))
		p.texto = "Previsão de entrega em " + br.DataBR(txt(c, "prevista_em")) + "."
		if b, _ := c["confirmado"].(bool); b {
			p.texto += " O fornecedor tinha confirmado a data."
		}
		p.link = "/estoque/compras-produtos/atrasadas"
	case eventos.PropostaVista:
		p.aviso = PropostaVista
		p.titulo = "Cliente abriu o orçamento nº " + strconv.Itoa(inteiro(c, "numero"))
		p.texto = txt(c, "cliente_nome") + " abriu o link da proposta agora."
		p.link = "/orcamentos/" + e.AgregadoID.String()
		u := uuidDe(c, "usuario_id")
		if u == nil {
			return p, false, nil // sem dono do orçamento (nem vendedor com acesso): ninguém a avisar
		}
		p.so = []uuid.UUID{*u}
	case eventos.DevolucaoCriada:
		p.aviso = Devolucao
		p.titulo = "Devolução registrada"
		if cod := txt(c, "codigo"); cod != "" {
			p.titulo = "Devolução " + cod + " registrada"
		}
		var partes []string
		if e.AtorNome != "" {
			partes = append(partes, "Por "+e.AtorNome)
		}
		if v := txt(c, "venda"); v != "" {
			partes = append(partes, "venda "+v)
		}
		if v := txt(c, "valor"); v != "" {
			partes = append(partes, "R$ "+br.Moeda(v))
		}
		p.texto = strings.Join(partes, ", ")
		p.link = "/vendas/devolucoes"
	case eventos.AprovacaoSolicitada, eventos.AprovacaoAprovada, eventos.AprovacaoRejeitada:
		return montarAprovacao(ctx, tx, e, c, p)
	case eventos.McpPedidoSolicitado, eventos.McpPedidoAprovado, eventos.McpPedidoRejeitado, eventos.McpPedidoExpirado, eventos.McpPedidoFalhou:
		return montarPedidoMCP(e, c, p)
	case eventos.SegurancaAlerta:
		return montarSeguranca(c, p)
	case eventos.SatisfacaoNotaBaixa:
		p.aviso = SatisfacaoBaixa
		p.titulo = fmt.Sprintf("Nota %d na pesquisa de satisfação", inteiro(c, "nota"))
		if n := inteiro(c, "numero_venda"); n > 0 {
			p.titulo += fmt.Sprintf(" (venda %d)", n)
		}
		p.texto = pt.Reticencias(txt(c, "comentario"), 300)
		if p.texto == "" {
			p.texto = "O cliente não deixou comentário."
		}
		p.link = "/relatorios/vendas/satisfacao"
	case eventos.PedidoParado, eventos.MetaEmRisco, eventos.CreditoEstourado, eventos.LoteVencendo, eventos.LoteVencido, eventos.CustoSubiu:
		return montarAcompanhamento(ctx, tx, e, c, p)
	case eventos.CanalPerguntaNova:
		p.aviso = CanalPergunta
		p.titulo = "Nova pergunta no " + nomeCanal(txt(c, "canal"))
		if a := txt(c, "anuncio"); a != "" {
			p.titulo += ": " + pt.Reticencias(a, 80)
		}
		p.texto = pt.Reticencias(txt(c, "texto"), 300)
		p.link = "/canais/perguntas"
	case eventos.CanalPrivacidadeDados:
		p.aviso, p.categoria, p.link = CanalPrivacidade, CatSistema, "/canais/privacidade"
		p.titulo, p.texto = txt(c, "titulo"), txt(c, "texto")
	case eventos.EntradaXMLRecebida:
		p.aviso = EntradaXML
		p.link = "/fiscal/notas-compras"
		p.titulo, p.texto, p.importancia = montarEntradaXML(c)
	default:
		return p, false, nil
	}
	return p, true, nil
}

// montarEntradaXML (CON-10): o resumo de um e-mail de XMLs. Fora da lista de confiáveis pede ação; erro e parcial chamam atenção.
func montarEntradaXML(c map[string]any) (titulo, texto, importancia string) {
	n := func(k string) int { v, _ := c[k].(float64); return int(v) }
	de := pt.Reticencias(txt(c, "remetente"), 80)
	switch txt(c, "estado") {
	case "aguardando_confirmacao":
		return "XML de compras espera sua confirmação", "E-mail de " + de + " fora da lista de remetentes confiáveis. Confirme ou descarte em Notas de compras.", ImpAtencao
	case "erro":
		return "E-mail com XML de compras não foi importado", "E-mail de " + de + ": nenhuma nota entrou. Veja o motivo em Notas de compras.", ImpAtencao
	case "parcial":
		return "XML de compras importado em parte", fmt.Sprintf("E-mail de %s: %s, %d já %s, %d com problema.", de, pt.Plural(n("importadas"), "importada", "importadas"),
			n("duplicadas"), pt.Forma(n("duplicadas"), "existia", "existiam"), n("erros")+n("nao_suportados")), ImpAtencao
	}
	return "XML de compras recebido por e-mail", fmt.Sprintf("E-mail de %s: %s, %d já %s.", de, pt.Plural(n("importadas"), "nota importada", "notas importadas"),
		n("duplicadas"), pt.Forma(n("duplicadas"), "existia", "existiam")), ImpInfo
}

// montarAcompanhamento (NOT-02, LOT-01 e NOT-03): venda parada, meta em risco, limite de crédito estourado, lote vencendo ou vencido e custo que subiu.
// Sem dado além do necessário: nome do produto ou cliente, números do fato e o link da tela.
func montarAcompanhamento(ctx context.Context, tx pgx.Tx, e eventos.EventoSistema, c map[string]any, p pronto) (pronto, bool, error) {
	switch e.Tipo {
	case eventos.PedidoParado:
		var cliente string
		if id := uuidDe(c, "cliente_id"); id != nil {
			nome, _, err := db.NomeDeComExcluidos(ctx, tx, "pessoas", *id)
			if err != nil {
				return p, false, err
			}
			cliente = nome
		}
		p.aviso, p.link = PedidoParado, "/vendas/"+e.AgregadoID.String()
		p.titulo = fmt.Sprintf("Venda nº %d aprovada e parada há %s", inteiro(c, "numero_venda"), pt.Plural(inteiro(c, "dias"), "dia", "dias"))
		p.texto = strings.TrimSpace(cliente + " · R$ " + br.Moeda(txt(c, "total")) + ". Ainda sem lançar o financeiro.")
		p.texto = strings.TrimPrefix(p.texto, "· ")
	case eventos.MetaEmRisco:
		nome, err := nomeLoja(ctx, tx, num.ValOu(loja(e, c), e.AgregadoID))
		if err != nil {
			return p, false, err
		}
		p.aviso, p.link = MetaEmRisco, "/vendas/auxiliares"
		p.titulo = "Meta de " + mesBR(txt(c, "mes")) + " em risco: " + nome
		p.texto = fmt.Sprintf("Ritmo atual projeta R$ %s (%s%% da meta de R$ %s). Vendido até ontem: R$ %s.",
			br.Moeda(txt(c, "projecao")), br.Virgula(txt(c, "pct")), br.Moeda(txt(c, "meta")), br.Moeda(txt(c, "realizado")))
	case eventos.CreditoEstourado:
		nome, achou, err := db.NomeDeComExcluidos(ctx, tx, "pessoas", e.AgregadoID)
		if err != nil || !achou {
			return p, false, err
		}
		p.aviso, p.link = CreditoEstourado, "/cadastros/clientes/"+e.AgregadoID.String()
		p.titulo = "Cliente acima do limite de crédito: " + pt.Reticencias(nome, 80)
		p.texto = fmt.Sprintf("A venda de R$ %s passou do limite de R$ %s", br.Moeda(txt(c, "esta_venda")), br.Moeda(txt(c, "limite")))
		if por := txt(c, "liberado_por"); por != "" {
			p.texto += ", liberada por " + por
		}
		p.texto += "."
	case eventos.CustoSubiu:
		nome, err := nomeLoja(ctx, tx, num.ValOu(loja(e, c), e.AgregadoID))
		if err != nil {
			return p, false, err
		}
		n := inteiro(c, "produtos")
		p.aviso, p.link = CustoSubiu, "/relatorios/estoque/custo-que-subiu"
		p.titulo = fmt.Sprintf("Custo subiu em %s: %s", pt.Plural(n, "produto", "produtos"), nome)
		p.texto = fmt.Sprintf("Maior alta: %s (+%s%%). Veja «Custo que subiu» em Relatórios › Estoque.", pt.Reticencias(txt(c, "produto"), 80), br.Virgula(txt(c, "alta_pct")))
	default: // LoteVencendo, LoteVencido
		var produto, lote string
		if err := tx.QueryRow(ctx, `SELECT i.nome, l.codigo FROM item_lotes l JOIN itens i ON i.id = l.item_id WHERE l.id = $1`, e.AgregadoID).Scan(&produto, &lote); err == pgx.ErrNoRows {
			return p, false, nil
		} else if err != nil {
			return p, false, err
		}
		lj := num.ValOu(loja(e, c), uuid.Nil)
		nomeLj, err := nomeLoja(ctx, tx, lj)
		if err != nil {
			return p, false, err
		}
		situacao := "vence_logo"
		p.aviso = LoteVencendo
		p.titulo = fmt.Sprintf("Lote %s de %s vence %s", lote, pt.Reticencias(produto, 80), emDias(inteiro(c, "dias")))
		if e.Tipo == eventos.LoteVencido {
			situacao, p.aviso = "vencido", LoteVencido
			p.titulo = fmt.Sprintf("Lote %s de %s venceu há %s", lote, pt.Reticencias(produto, 80), pt.Plural(max(-inteiro(c, "dias"), 1), "dia", "dias"))
		}
		p.texto = fmt.Sprintf("Saldo %s na %s. Validade %s.", br.Quantidade(txt(c, "saldo")), nomeLj, br.DataBR(txt(c, "validade")))
		p.link = "/estoque/lotes?situacao=" + situacao + "&loja_id=" + lj.String()
	}
	return p, true, nil
}

// loja é a loja do fato: a do evento ou a da carga.
func loja(e eventos.EventoSistema, c map[string]any) *uuid.UUID {
	if e.LojaID != nil {
		return e.LojaID
	}
	return uuidDe(c, "loja_id")
}

// mesBR converte «2026-12» em «dezembro/2026».
func mesBR(s string) string {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return s
	}
	meses := []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
	return fmt.Sprintf("%s/%d", meses[t.Month()-1], t.Year())
}

func nomeCanal(canal string) string {
	switch canal {
	case "ml":
		return "Mercado Livre"
	case "shopee":
		return "Shopee"
	}
	return "canal de venda"
}

// montarSeguranca (S-09): o alerta já traz o texto pronto (sem segredo) e quem o recebe, conforme a escolha da empresa.
func montarSeguranca(c map[string]any, p pronto) (pronto, bool, error) {
	if sino, ok := c["sino"].(bool); ok && !sino {
		return p, false, nil
	}
	p.aviso, p.categoria, p.link = SegurancaAlerta, CatSistema, "/configuracoes/seguranca"
	p.titulo, p.texto = txt(c, "titulo"), txt(c, "texto")
	if txt(c, "severidade") != "alta" {
		p.importancia = ImpAtencao
	}
	if ids, ok := c["destinatarios"].([]any); ok {
		for _, v := range ids {
			if s, ok := v.(string); ok {
				if id, err := uuid.Parse(s); err == nil {
					p.so = append(p.so, id)
				}
			}
		}
	}
	if len(p.so) == 0 {
		return p, false, nil
	}
	p.loja = nil
	return p, true, nil
}

// montarPedidoMCP (P-01b): quem aprova recebe o pedido novo (menos a pessoa que conectou o agente, quando a empresa
// não deixa aprovar o próprio pedido); a pessoa que conectou o agente recebe o desfecho.
func montarPedidoMCP(e eventos.EventoSistema, c map[string]any, p pronto) (pronto, bool, error) {
	titulo, agente := txt(c, "titulo"), txt(c, "agente")
	p.categoria, p.link = CatSistema, "/configuracoes/aprovacoes-mcp/"+e.AgregadoID.String()
	dono := uuidDe(c, "solicitante_usuario_id")
	switch e.Tipo {
	case eventos.McpPedidoSolicitado:
		p.aviso = McpPedida
		p.titulo = "Aprovação pedida: " + titulo
		p.texto = strings.TrimSpace(agente + " solicita salvar estes dados e aguarda aprovação.")
		if txt(c, "risco") == "alto" {
			p.importancia = ImpCritica
		}
		if dono != nil && c["dono_nao_aprova"] == true {
			p.menos = *dono
		}
	default:
		p.aviso = McpDecidida
		if dono == nil {
			return p, false, nil
		}
		p.so = []uuid.UUID{*dono}
		switch e.Tipo {
		case eventos.McpPedidoAprovado:
			p.titulo, _ = aprovacaomcp.Desfecho(titulo, false, "")
			p.texto = "Aprovado por " + txt(c, "decisor") + "."
		case eventos.McpPedidoRejeitado:
			p.titulo, p.importancia = "Rejeitado: "+titulo, ImpAtencao
			p.texto = "Rejeitado por " + txt(c, "decisor") + "."
			if m := txt(c, "motivo"); m != "" {
				p.texto += " Motivo: " + m
			}
		case eventos.McpPedidoExpirado:
			p.titulo, p.importancia = "Expirou sem decisão: "+titulo, ImpAtencao
			p.texto = "Não houve decisão no prazo; o agente precisa solicitar novamente."
		default:
			p.titulo, p.texto = aprovacaomcp.Desfecho(titulo, true, txt(c, "erro"))
			p.importancia = ImpAtencao
			if sem := acesso.TextoSemQuantias(p.texto); sem != p.texto { // custo-58: a recusa é gravada com as quantias
				p.semCusto = sem
			}
		}
	}
	return p, true, nil
}

func montarAprovacao(ctx context.Context, tx pgx.Tx, e eventos.EventoSistema, c map[string]any, p pronto) (pronto, bool, error) {
	var solicitante *uuid.UUID
	var teto string
	if err := tx.QueryRow(ctx, `SELECT solicitante_usuario_id, coalesce(teto_chave, '') FROM aprovacoes WHERE id = $1`, e.AgregadoID).Scan(&solicitante, &teto); err == pgx.ErrNoRows {
		return p, false, nil
	} else if err != nil {
		return p, false, err
	}
	alvo := uuidDe(c, "alvo_id")
	compra := txt(c, "tipo") == "compra"
	oque := fmt.Sprintf("pagamento da conta nº %d", inteiro(c, "alvo_numero"))
	// p.link é a lista, para o evento sem alvo; com alvo, vale a mesma rota da fila (app_aprovacao_rota)
	const fila = "/configuracoes/aprovacoes-mcp"
	p.categoria, p.link = CatFinanceiro, "/financeiro/contas-a-pagar"
	if compra {
		oque = fmt.Sprintf("compra nº %d", inteiro(c, "alvo_numero"))
		p.categoria, p.link = CatCompras, "/estoque/compras-produtos"
	}
	if txt(c, "tipo") == "venda" { // ALC-02: o alvo é o pedido
		oque = fmt.Sprintf("venda nº %d", inteiro(c, "alvo_numero"))
		p.categoria, p.link = CatVendas, "/vendas"
	}
	valor := ""
	if v := txt(c, "valor"); v != "" {
		valor = "R$ " + br.Moeda(v)
	}
	if txt(c, "tipo") == "exportacao" {
		oque = "exportação"
		p.categoria, p.link = CatSistema, "/relatorios"
		valor = strings.SplitN(txt(c, "valor"), ".", 2)[0] + " linhas"
	}
	if alvo != nil {
		var rota string
		if err := tx.QueryRow(ctx, `SELECT app_aprovacao_rota($1,$2)`, txt(c, "tipo"), *alvo).Scan(&rota); err != nil {
			return p, false, err
		}
		// a fila só serve para quem vai decidir: o aviso da decisão, sem documento próprio, continua na lista de sempre
		if rota != fila || e.Tipo == eventos.AprovacaoSolicitada {
			p.link = rota
		}
	}
	motivo := txt(c, "motivo")
	switch e.Tipo {
	case eventos.AprovacaoSolicitada:
		p.aviso = AprovacaoPedida
		p.titulo = "Aprovação pedida: " + oque
		p.texto = strings.TrimSpace(txt(c, "solicitante") + " pede aprovação de " + valor + ".")
		if teto != "" {
			p.texto += " Aprovar libera o limite: " + consumo.NomeDoTeto(teto) + "."
		}
		if motivo != "" {
			p.texto += " Motivo: " + motivo
		}
		if solicitante != nil {
			p.menos = *solicitante
		}
		deCompra := compra
		if !deCompra && txt(c, "tipo") == "pagamento" && alvo != nil { // o pagamento pedido para uma compra leva o total dela
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compras WHERE id = $1)`, *alvo).Scan(&deCompra); err != nil {
				return p, false, err
			}
		}
		if deCompra && valor != "" {
			p.semCusto = strings.Replace(p.texto, " aprovação de "+valor+".", " aprovação.", 1)
		}
	default:
		p.aviso = AprovacaoDecidida
		if solicitante == nil {
			return p, false, nil
		}
		p.so = []uuid.UUID{*solicitante}
		if e.Tipo == eventos.AprovacaoAprovada {
			p.titulo, p.importancia = "Aprovado: "+oque, ImpInfo
			p.texto = "Aprovado por " + txt(c, "decisor") + "."
		} else {
			p.titulo, p.importancia = "Rejeitado: "+oque, ImpAtencao
			p.texto = "Rejeitado por " + txt(c, "decisor") + "."
			if motivo != "" {
				p.texto += " Motivo: " + motivo
			}
		}
	}
	return p, true, nil
}

func nomeLoja(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	nome, achou, err := db.NomeDe(ctx, tx, "lojas", id)
	if err == nil && !achou {
		return "loja", nil
	}
	return nome, err
}

// ---------- Leitura da carga e formatação ----------

func txt(c map[string]any, k string) string {
	switch v := c[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func inteiro(c map[string]any, k string) int {
	switch v := c[k].(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func uuidDe(c map[string]any, k string) *uuid.UUID {
	id, err := uuid.Parse(txt(c, k))
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

// emDias: «hoje», «amanhã» ou «em N dias».
func emDias(dias int) string {
	switch {
	case dias <= 0:
		return "hoje"
	case dias == 1:
		return "amanhã"
	}
	return "em " + strconv.Itoa(dias) + " dias"
}

// urgenciaDe: só o aviso informativo é de baixa urgência (não acorda um aparelho dormindo).
func urgenciaDe(importancia string) string {
	if importancia == ImpInfo {
		return "low"
	}
	return "normal"
}
