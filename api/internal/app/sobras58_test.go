package app_test

// sobras-58: três sobras. (1) O «Desfazer» do Assistente diz o que mudou na tela em vez de «o estoque já foi usado»; (2) CONV-57a: os
// arquivos dos números sem cadastro podem ser apagados de uma vez; (3) APROV-01: o aviso de aprovação por WhatsApp que cairia no horário
// de silêncio sai no fim dele, se o pedido continuar pendente. Nada vai a um provedor de verdade.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mensageria"
)

func TestSobras58DesfazerTransferenciaCancelada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Cancelada")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	ligarTransito(t, c)
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM transferencias`)
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/cancelar", map[string]any{}), 200)
	saldo := saldoSys(t, h, x.arroz, x.b.loja)

	r := desfazerTexto(t, c)
	if m, _ := r["mensagem"].(string); !strings.Contains(m, "já foi cancelada") || strings.Contains(m, "já foi usado") {
		t.Fatalf("cancelada na tela: %v", r)
	}
	if s := saldoSys(t, h, x.arroz, x.b.loja); s != saldo {
		t.Fatalf("o saldo mudou: %s -> %s", saldo, s)
	}
	if contarSys(t, h, `SELECT count(*) FROM transferencias`) != 1 || contarSys(t, h, `SELECT count(*) FROM ia_passos WHERE estado = 'ativo'`) != 1 {
		t.Fatal("a recusa não pode criar outra transferência nem gastar o passo")
	}
}

// O saldo falta no destino porque chegou menos do que saiu: o que se diz é que a transferência mudou, não que o estoque foi usado.
func TestSobras58DesfazerTransferenciaRecebidaComFalta(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Falta")
	montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	ligarTransito(t, c)
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM transferencias`)
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{"itens": []map[string]any{{"ordem": 1, "qtd_recebida": "2", "motivo": "avaria no transporte"}}}), 200)
	r := desfazerTexto(t, c)
	if m, _ := r["mensagem"].(string); !strings.Contains(m, "mudou depois") || strings.Contains(m, "já foi usado") {
		t.Fatalf("recebida com falta: %v", r)
	}
	if contarSys(t, h, `SELECT count(*) FROM transferencias`) != 1 {
		t.Fatal("criou a volta")
	}
}

// Entrada desfeita depois de a loja ser zerada: o motivo é a contagem, não o consumo.
func TestSobras58DesfazerEntradaDepoisDeZerar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Zerada")
	montarVendas(t, c)
	o := falarVivo(t, c, "entrada de 5 arroz")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	expect(t, c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{"observacoes": "inventário"}), 201)
	r := desfazerTexto(t, c)
	if m, _ := r["mensagem"].(string); !strings.Contains(m, "contado ou zerado") || strings.Contains(m, "já foi usado") {
		t.Fatalf("zerada depois da entrada: %v", r)
	}
}

type espacoSemCadastro struct {
	Arquivos int   `json:"arquivos"`
	Bytes    int64 `json:"bytes"`
	Cota     int64 `json:"cota"`
	Faixas   []struct {
		Dias     int       `json:"dias"`
		AntesDe  time.Time `json:"antes_de"`
		Arquivos int       `json:"arquivos"`
		Bytes    int64     `json:"bytes"`
	} `json:"faixas"`
}

func (e espacoSemCadastro) faixa(t *testing.T, dias int) (antes time.Time, arquivos int, bytes int64) {
	t.Helper()
	for _, f := range e.Faixas {
		if f.Dias == dias {
			return f.AntesDe, f.Arquivos, f.Bytes
		}
	}
	t.Fatalf("sem a faixa de %d dias: %+v", dias, e.Faixas)
	return
}

func lerEspaco(t *testing.T, c *client) espacoSemCadastro {
	t.Helper()
	r := c.do("GET", "/v1/conversas/espaco-sem-cadastro", nil)
	expect(t, r, 200)
	var e espacoSemCadastro
	r.JSON(&e)
	return e
}

func TestSobras58ApagarArquivosSemCadastro(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Espaco Sem Cadastro", 0)
	outra := montarMsg(t, h, "Espaco Sem Cadastro B", 0)
	h.app.MensageriaFake.Reiniciar()
	inst := instanciaDe(t, h, x.tenant)
	const estranho, outroEstranho, cliente, depois = "5575999990081", "5575999990082", "5575999990083", "5575999990084"
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do Arquivo", "celular": "(75) 99999-0083"}), 201)

	convA, velho := mandaArquivo(t, h, x.c, inst, estranho, "ec1", midiaPDF)
	_, novo := mandaArquivo(t, h, x.c, inst, outroEstranho, "ec2", midiaPDF)
	convCli, doCliente := mandaArquivo(t, h, x.c, inst, cliente, "ec3", midiaPDF)
	// escreveu antes de ser cadastrado: a conversa continua sem cliente, mas o número agora é de um
	convDepois, doDepois := mandaArquivo(t, h, x.c, inst, depois, "ec4", midiaPDF)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cadastrado Depois", "celular": "(75) 99999-0084"}), 201)
	for _, m := range []mensageria.MensagemContato{velho, novo, doCliente, doDepois} {
		if m.Arquivo.Estado != mensageria.MidiaGuardada {
			t.Fatalf("preparo: %+v", m.Arquivo)
		}
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversa_msgs SET criado_em = now() - interval '40 days' WHERE id IN ($1, $2, $3)`, velho.ID, doCliente.ID, doDepois.ID); err != nil {
		t.Fatal(err)
	}

	um := int64(len(midiaPDF))
	e := lerEspaco(t, x.c)
	// o número cadastrado depois sai da conta: o que se mostra é o que se pode apagar
	if e.Bytes != 2*um || e.Cota != mensageria.CotaDesconhecidos {
		t.Fatalf("uso: %+v", e)
	}
	if _, n, b := e.faixa(t, 0); n != 2 || b != 2*um {
		t.Fatalf("todos: %d %d", n, b)
	}
	_, n30, b30 := e.faixa(t, 30)
	if n30 != 1 || b30 != um {
		t.Fatalf("mais de 30 dias: %d %d", n30, b30)
	}
	if o := lerEspaco(t, outra.c); o.Arquivos != 0 || o.Bytes != 0 {
		t.Fatalf("outra empresa não vê: %+v", o)
	}

	// só quem responde apaga; a data no futuro é recusada; outra empresa não apaga o que não é dela
	soVe := usuarioCom(t, h, x.c, "So Ve Espaco", "sove.espaco@nitrous.test", []string{"conversas.ver"})
	corpo := confirmacao(t, x.c, 30)
	expect(t, soVe.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo), 403)
	futuro := confirmacao(t, x.c, 30)
	futuro["antes_de"] = time.Now().Add(time.Hour)
	expect(t, x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", futuro), 422)
	// a confirmação de uma empresa não serve para outra
	r := outra.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
	expect(t, r, 409)
	if arquivosEm(t, dir) != 4 {
		t.Fatalf("outra empresa apagou: %s", r.Body)
	}

	r = x.c.do("POST", "/v1/conversas/espaco-sem-cadastro/apagar", corpo)
	expect(t, r, 200)
	if r.M()["arquivos"] != float64(1) || r.M()["bytes"] != float64(um) {
		t.Fatalf("apagar os antigos: %s", r.Body)
	}
	esperarArquivos(t, dir, 3)
	det := detalheConversa(t, x.c, convA)
	if m := det.Mensagens[0]; m.Arquivo == nil || m.Arquivo.Estado != mensageria.MidiaApagada || m.Texto == "" {
		t.Fatalf("a mensagem continua, sem o arquivo: %+v", m)
	}
	for _, conv := range []uuid.UUID{convCli, convDepois} {
		if m := detalheConversa(t, x.c, conv).Mensagens[0]; m.Arquivo.Estado != mensageria.MidiaGuardada {
			t.Fatalf("apagou o arquivo de um cliente: %+v", m.Arquivo)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'arquivo_apagado' AND entidade_id = $2`, x.tenant, velho.ID); n != 1 {
		t.Fatalf("auditoria: %d", n)
	}

	// MCP: a leitura é direta; apagar espera a aprovação de uma pessoa e só então acontece
	ag, _ := novoAgente(t, h, x.c, "Agente do Espaço")
	res, err := ag.s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_arquivos_sem_cadastro", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("ver_arquivos_sem_cadastro: %v %+v", err, res)
	}
	var lido espacoSemCadastro
	bruto, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(bruto, &lido); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := lido.faixa(t, 0); n != 1 {
		t.Fatalf("sobrou um arquivo de desconhecido: %+v", lido)
	}
	argumentos := confirmacao(t, x.c, 0)
	if argumentos["arquivos"] != float64(1) || argumentos["tamanho"] == "" {
		t.Fatalf("quem aprova precisa ver quantos e quanto: %+v", argumentos)
	}
	pedido := pendenteDe(t, ag.chama("apagar_arquivos_sem_cadastro", argumentos))
	if arquivosEm(t, dir) != 3 {
		t.Fatal("o agente apagou sem aprovação")
	}
	// entre o pedido e a aprovação chega outro arquivo: a aprovação apaga só o que foi confirmado
	_, chegou := mandaArquivo(t, h, x.c, inst, "5575999990085", "ec5", midiaPDF)
	if chegou.Arquivo.Estado != mensageria.MidiaGuardada {
		t.Fatalf("preparo: %+v", chegou.Arquivo)
	}
	aprovarPedidoMCP(t, x.c, pedido)
	esperarArquivos(t, dir, 3)
}

// APROV-01: no horário de silêncio o aviso fica na fila e sai no fim dele; decidido ou vencido nesse meio tempo, não sai.
func TestSobras58AvisoDeAprovacaoEsperaOSilencio(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Aviso no Silencio", 0)
	c := x.c
	v := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Aprovasilencio", []string{"alcada.aprovar", "alcada.ver"})
	gravarCelular(t, h, x.tenant, true)
	definirAlcada(t, c, "venda", "70,00", true, nil)
	expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": true, "whatsapp": true}}}), 200)
	sys := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	silenciar := func() {
		sys(`UPDATE msg_canais SET silencio_inicio = ((now() AT TIME ZONE 'America/Sao_Paulo') - interval '1 hour')::time,
			silencio_fim = ((now() AT TIME ZONE 'America/Sao_Paulo') + interval '1 hour')::time WHERE tenant_id = $1`, x.tenant)
	}
	amanheceu := func(id uuid.UUID) {
		sys(`UPDATE msg_canais SET silencio_inicio = NULL, silencio_fim = NULL WHERE tenant_id = $1`, x.tenant)
		sys(`UPDATE msg_outbox SET proxima_em = now() WHERE id = $1`, id)
	}
	// pede a aprovação no silêncio: o aviso entra na fila e a rodada o adia para o fim
	pedirNoSilencio := func() (string, uuid.UUID) {
		t.Helper()
		silenciar()
		ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00"))
		for n := 1; n > 0; { // o preparo gera mais eventos do que cabe em poucas rodadas: esvazia a fila
			var err error
			if n, err = h.app.Eventos.Rodada(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		var id uuid.UUID
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM msg_outbox WHERE origem = 'aprovacao' AND origem_id = $1`, ap).Scan(&id); err != nil {
			t.Fatalf("o aviso foi descartado no silêncio: %v", err)
		}
		x.fake.Reiniciar()
		x.rodar(t)
		if l := x.linha(t, id); l.estado != "pendente" || l.tentativas != 0 || l.proxima.Before(time.Now().Add(30*time.Minute)) || len(x.fake.Enviadas()) != 0 {
			t.Fatalf("esperando o fim do silêncio: %+v", l)
		}
		return ap, id
	}

	_, id := pedirNoSilencio()
	amanheceu(id)
	x.rodar(t)
	if l := x.linha(t, id); l.estado != "enviada" || len(x.fake.Enviadas()) != 1 {
		t.Fatalf("fim do silêncio, pedido pendente: %+v", l)
	}

	ap, id := pedirNoSilencio()
	expect(t, a.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	amanheceu(id)
	x.encerrada(t, id, mensageria.MotivoSemPendencia)

	ap, id = pedirNoSilencio()
	sys(`UPDATE aprovacoes SET expira_em = now() - interval '1 minute' WHERE id = $1`, ap)
	amanheceu(id)
	x.encerrada(t, id, mensageria.MotivoSemPendencia)

	const naoRecebe = "A pessoa não recebe mais este aviso neste número."
	aviso := func(sino, zap bool) {
		t.Helper()
		expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": sino, "whatsapp": zap}}}), 200)
	}
	_, id = pedirNoSilencio()
	aviso(true, false) // desligou o WhatsApp durante a noite
	amanheceu(id)
	x.encerrada(t, id, naoRecebe)
	aviso(true, true)

	_, id = pedirNoSilencio()
	sys(`UPDATE usuario_celular SET numero = '+5575988880000' WHERE tenant_id = $1`, x.tenant) // trocou o número
	amanheceu(id)
	x.encerrada(t, id, naoRecebe)
	gravarCelular(t, h, x.tenant, true)

	_, id = pedirNoSilencio()
	sys(`UPDATE users SET ativo = false WHERE tenant_id = $1 AND email LIKE 'aprovasilencio%'`, x.tenant) // foi desativada
	amanheceu(id)
	x.encerrada(t, id, naoRecebe)
}
