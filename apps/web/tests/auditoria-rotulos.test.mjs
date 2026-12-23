import assert from "node:assert/strict";
import test from "node:test";
import {
  ROTULO_ACAO_DESCONHECIDA, ROTULOS_CLIENTE, ROTULOS_CONTA_FIXA, ROTULOS_LANCAMENTO, ROTULOS_PEDIDO, rotuloAcaoCliente, rotuloAcaoLancamento, rotuloAcaoPedido,
} from "../src/lib/auditoria-rotulos.ts";

// As ações que o Go grava para o lançamento (`audit.Log(ctx, tx, "lancamento", …)`): as 19 do lançamento, mais os 2 anexos (do `cadastros`) e as 3 da aprovação de pagamento (`aprovacao_<acao>`), as 2 do envio do boleto (BOL-01), as 4 da maquininha Point (MP-04), a cobrança confirmada com boleto ou Pix em aberto (MP-04c), com `envio_<situação>` aberto em `enviado` e `falhou`.
const ACOES_DO_GO = [
  "criado", "atualizado", "baixa", "baixa_estornada", "cancelado", "excluido", "pix_gerado", "pix_enviado", "anexo_adicionado", "anexo_removido",
  "boleto_gerado", "conciliacao_desfeita", "conciliado", "envio_enviado", "envio_falhou", "mp_link_cancelado", "mp_link_gerado", "mp_pago", "mp_pagamento_resolvido",
  "nfse_rascunho", "orcamento_excecao", "pix_api_gerado", "pix_api_pago", "aprovacao_solicitada", "aprovacao_aprovada", "aprovacao_rejeitada", "aprovacao_nivel_aprovado", "aprovacao_voto_registrado", "boleto_enviado", "boleto_destino_alterado",
  "mp_point_enviada", "mp_point_paga", "mp_point_cancelada", "mp_point_estornada", "cobranca_com_boleto_aberto", "cobranca_com_link_ativo",
];

test("toda ação do lançamento tem rótulo em português e sem código no texto", () => {
  for (const a of ACOES_DO_GO) {
    const r = rotuloAcaoLancamento(a);
    assert.equal(r.codigo, undefined, a);
    assert.notEqual(r.texto, ROTULO_ACAO_DESCONHECIDA, a);
    assert.ok(!r.texto.includes("_"), a);
  }
  assert.equal(Object.keys(ROTULOS_LANCAMENTO).length, ACOES_DO_GO.length);
});

test("os textos que já existiam não mudam", () => {
  const antes = {
    criado: "Lançamento criado", atualizado: "Dados alterados", baixa: "Baixa registrada", baixa_estornada: "Confirmação cancelada (baixa estornada)",
    cancelado: "Lançamento cancelado", excluido: "Lançamento excluído", pix_gerado: "Pix gerado", pix_enviado: "Pix enviado por e-mail",
    anexo_adicionado: "Anexo adicionado", anexo_removido: "Anexo removido",
  };
  for (const [a, t] of Object.entries(antes)) assert.equal(rotuloAcaoLancamento(a).texto, t);
});

test("rótulos novos", () => {
  assert.equal(rotuloAcaoLancamento("conciliado").texto, "Conciliado com o extrato");
  assert.equal(rotuloAcaoLancamento("pix_api_pago").texto, "Pago pelo Pix (banco)");
  assert.equal(rotuloAcaoLancamento("boleto_gerado").texto, "Boleto gerado");
});

test("prefixo envio_ vale para situação nova; ação desconhecida mostra «Atualização do sistema» e guarda o código", () => {
  assert.deepEqual(rotuloAcaoLancamento("envio_reenviado"), { texto: "Envio de documento", codigo: "envio_reenviado" });
  assert.deepEqual(rotuloAcaoLancamento("coisa_nova"), { texto: "Atualização do sistema", codigo: "coisa_nova" });
});

// UX-38: pedido e cliente (ficha de cliente e de fornecedor).
const ACOES_PEDIDO = [
  "criado", "atualizado", "situacao_alterada", "venda_gerada", "venda_excluida", "excluido", "agrupado", "limite_liberado", "liberacao_gerente",
  "aprovacao_solicitada", "aprovacao_aprovada", "aprovacao_rejeitada", "aprovacao_nivel_aprovado", "aprovacao_voto_registrado", "prazo_liberado", "limite_consumo", "assinado", "devolucao_registrada", "nota_servico_falhou",
  "opcionais_escolhidos", "opcionais_descartados", "motivo_perda", "venda_da_troca", "link_rastreio", "link_gerado", "link_cancelado",
];

test("toda ação do pedido tem frase em português, sem código", () => {
  for (const a of ACOES_PEDIDO) {
    const r = rotuloAcaoPedido(a);
    assert.equal(r.codigo, undefined, a);
    assert.ok(!r.texto.includes("_"), a);
  }
  assert.equal(Object.keys(ROTULOS_PEDIDO).length, ACOES_PEDIDO.length);
  assert.equal(rotuloAcaoPedido("assinado").texto, "foi assinado pelo cliente");
  assert.equal(rotuloAcaoPedido("devolucao_registrada").texto, "teve uma devolução registrada");
  assert.equal(rotuloAcaoPedido("motivo_perda").texto, "foi dado como perdido");
});

test("as frases do pedido que já existiam não mudam", () => {
  const antes = {
    criado: "foi cadastrado no sistema", atualizado: "foi alterado", situacao_alterada: "teve a situação alterada", venda_gerada: "virou venda",
    venda_excluida: "teve a venda excluída (voltou a ser orçamento)", excluido: "foi excluído", agrupado: "foi agrupado em outro documento",
    limite_liberado: "teve o limite de crédito do cliente liberado pelo gerente", liberacao_gerente: "teve uma liberação do gerente",
  };
  for (const [a, t] of Object.entries(antes)) assert.equal(rotuloAcaoPedido(a).texto, t);
});

test("ação do pedido desconhecida continua a frase e guarda o código", () => {
  assert.deepEqual(rotuloAcaoPedido("coisa_nova"), { texto: "teve uma atualização do sistema", codigo: "coisa_nova" });
});

test("ações do cliente: as antigas não mudam e as novas têm rótulo (a chave antiga e a que o Go grava na ficha)", () => {
  const antes = {
    criado: "Cadastro criado", atualizado: "Dados alterados", excluido: "Cadastro excluído", ativar: "Ativado", inativar: "Inativado",
    trocar_vendedor: "Vendedor alterado", foto_alterada: "Foto alterada", anexo_adicionado: "Anexo adicionado", anexo_removido: "Anexo removido",
    situacao_venda_alterada: "Situação de venda alterada", venda_liberada_gerente: "Venda liberada pelo gerente",
  };
  for (const [a, t] of Object.entries(antes)) assert.equal(rotuloAcaoCliente(a).texto, t);
  assert.equal(rotuloAcaoCliente("venda_liberada").texto, "Venda liberada pelo gerente");
  assert.equal(rotuloAcaoCliente("venda_importada_cliente_bloqueado").texto, "Venda importada de canal com o cliente bloqueado");
  for (const a of Object.keys(ROTULOS_CLIENTE)) assert.ok(!rotuloAcaoCliente(a).texto.includes("_"), a);
  assert.deepEqual(rotuloAcaoCliente("coisa_nova"), { texto: ROTULO_ACAO_DESCONHECIDA, codigo: "coisa_nova" });
});

test("chave de API: a recusa por IP tem rótulo", async () => {
  const { ROTULOS_CHAVE } = await import("../src/lib/auditoria-rotulos.ts");
  // a linha de «Logs do sistema» é traduzida no servidor (LOGS-01): o teste dela está em api/internal/platform/rotuloslog
  assert.equal(ROTULOS_CHAVE.ip_negado, "Chave de API usada de um endereço fora da lista permitida");
});

// sobras-55: o histórico da conta fixa, inclusive o rateio antigo removido ao excluir plano de contas ou centro de custo.
test("toda ação da conta fixa tem rótulo em português e sem código", () => {
  const acoes = ["criada", "atualizada", "pausada", "reativada", "excluida", "fatura_gerada", "rateio_antigo_removido"];
  assert.deepEqual(Object.keys(ROTULOS_CONTA_FIXA).sort(), [...acoes].sort());
  for (const a of acoes) assert.ok(!ROTULOS_CONTA_FIXA[a].includes("_"), a);
});
