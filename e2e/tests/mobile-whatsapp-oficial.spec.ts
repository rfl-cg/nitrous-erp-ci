import { createHmac } from "node:crypto";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiLogada, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { recarregarAte } from "./helpers/esperas";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { itemAcaoFin } from "./helpers/financeiro-celular";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirEnvio, itemDoMenu, secaoDaPagina } from "./helpers/pedido-celular";

// WhatsApp oficial (Meta Cloud API):
// - conectar a conta na Central de integrações, ver webhook e modelos e escolher o provedor em Canais de mensagem;
// - WA-T1: enviar modelo aprovado de dentro da conversa (dentro e fora da janela de 24 h, consentimento e sem permissão);
// - WA-T2: enviar PDF de venda com modelo oficial com cabeçalho de documento (pedido_pdf);
// - WA-T3: ver o uso e gasto estimado por categoria da Meta em Canais de mensagem.
// A Graph API é o falso montado em /v1/teste/whatsapp-graph (nenhuma chamada real; token e2e-meta-token, número 100200300100, WABA 900800700600).
// Roda no computador e nos cinco perfis de toque (o nome mobile-*.spec.ts liga todos).

const SEGREDO_APP = "segredo-do-aplicativo-e2e";

test("WhatsApp oficial: conectar, modelos na conversa (WA-T1), PDF com modelo (WA-T2) e uso por categoria (WA-T3)", async ({ browser, page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque, largura } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "waoficial", empresa: "WhatsApp Oficial E2E", nome: "Operador WhatsApp", cnpj: "11222333000181", base, verificarGet: true }, info);
  let conexaoID = "";

  try {
    await entrar(page, api.email, { exato: true, titulo: "Operador" });

    await page.goto("/configuracoes/integracoes?app=whatsapp_oficial");
    const gaveta = page.getByRole("dialog", { name: /WhatsApp/ }).or(page.getByRole("complementary", { name: /WhatsApp/ }));
    await gaveta.getByRole("tab", { name: "Conexão" }).click();
    await gaveta.getByTestId("int-conectar").click();

    // 1) token errado: a Meta (o falso) recusa e nada é guardado
    await gaveta.getByLabel(/ID do número de telefone/).fill("100200300100");
    await gaveta.getByLabel(/ID da conta do WhatsApp Business/).fill("900800700600");
    await gaveta.getByLabel(/Token de acesso/).fill("token-que-nao-existe");
    await gaveta.getByLabel(/Segredo do aplicativo/).fill(SEGREDO_APP);
    await gaveta.getByLabel(/Token de verificação/).fill("verify-token-e2e-0123456789");
    await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
    await expect(gaveta.getByText(/token/i).first()).toBeVisible();
    await expect(gaveta).not.toContainText("token-que-nao-existe");

    // 2) token certo: conecta e os segredos não voltam na tela
    await gaveta.getByLabel(/Token de acesso/).fill("e2e-meta-token");
    await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
    await expect(page.getByText("Conectada.")).toBeVisible();
    await expect(gaveta).not.toContainText("e2e-meta-token");
    await expect(gaveta).not.toContainText(SEGREDO_APP);

    const detalhe = (await api.get("/integracoes/provedores/whatsapp_oficial")) as { conexoes_lista: { id: string }[] };
    conexaoID = detalhe.conexoes_lista[0]?.id ?? "";
    expect(conexaoID).not.toBe("");

    // 3) o painel do WhatsApp oficial: webhook e os modelos da conta (um aprovado, um em análise)
    const painel = gaveta.getByTestId("wa-oficial-config");
    await expect(painel).toBeVisible();
    await expect(painel.getByTestId("wa-oficial-webhook")).toBeVisible();
    const modelos = painel.getByTestId("wa-oficial-modelos");
    await expect(modelos).toContainText("pedido_enviado");
    await expect(modelos).toContainText("Aprovado");
    await expect(modelos).toContainText("oferta_natal");
    if (toque) await semRolagemLateral(page);

    // 4) escolher o provedor no canal de WhatsApp e ligá-lo no modo oficial
    await page.goto("/configuracoes/canais-mensagem");
    const sel = page.getByLabel(/Provedor do WhatsApp/);
    await expect(sel).toBeVisible();
    await expect(sel.locator("option", { hasText: "WhatsApp oficial (Meta)" })).toHaveCount(1);
    if (toque) await semRolagemLateral(page);
    await api.put("/canais-mensagem/whatsapp", { provedor: "meta_cloud", ativo: true, remetente: "+55 75 99999-0000" });

    // 5) WA-T1 — dentro da janela de 24 h (entrada pelo webhook assinado da Meta)
    const corpoWebhook = JSON.stringify({
      object: "whatsapp_business_account",
      entry: [
        {
          id: "900800700600",
          changes: [
            {
              field: "messages",
              value: {
                messaging_product: "whatsapp",
                metadata: { display_phone_number: "557599990000", phone_number_id: "100200300100" },
                contacts: [{ profile: { name: "Maria Oficial" }, wa_id: "5575999990101" }],
                messages: [{ from: "5575999990101", id: `wamid.e2e-in-${info.project.name}`, type: "text", text: { body: "Olá, quero saber do pedido" } }],
              },
            },
          ],
        },
      ],
    });
    const assinatura = "sha256=" + createHmac("sha256", SEGREDO_APP).update(corpoWebhook).digest("hex");
    const wh = await request.post(base + "/v1/publico/whatsapp/oficial", {
      headers: { "Content-Type": "application/json", "X-Hub-Signature-256": assinatura },
      data: corpoWebhook,
    });
    expect(wh.status(), await wh.text()).toBe(200);

    // conversa fora da janela e sem consentimento (criada por uma tentativa retida)
    await api.post("/canais-mensagem/whatsapp/oficial/enviar", {
      contato: "(75) 99999-0404",
      modelo: "pedido_enviado",
      variaveis: ["Carlos", "800"],
      chave: "e2e-retida",
    });

    await page.goto("/vendas/conversas");
    await expect(page.getByRole("heading", { level: 1, name: "Conversas" })).toBeVisible();

    // 5a) conversa com janela aberta: envia modelo aprovado (pedido_enviado) sem precisar de opt-in prévio
    await page.getByTestId("conversa-item").filter({ hasText: "Maria Oficial" }).click();
    const fio = page.getByTestId("conversa-fio");
    await expect(fio.getByTestId("conversa-oficial-barra")).toContainText("janela de 24 h aberta");
    await fio.getByTestId("conversa-abrir-modelo").click();
    const modalMod = page.getByTestId("conversa-modelo-modal");
    await expect(modalMod).toBeVisible();
    const selMod = modalMod.getByTestId("conversa-modelo-select");
    await expect(selMod.locator("option", { hasText: "pedido_enviado" })).toHaveCount(1);
    await expect(selMod.locator("option", { hasText: "oferta_natal" })).toHaveCount(1);
    await expect(selMod.locator("option", { hasText: "pedido_pdf" })).toHaveCount(0);
    await expect(selMod.locator("option", { hasText: "em_analise" })).toHaveCount(0);
    // marketing sem consentimento registrado fica bloqueado mesmo dentro da janela, com o motivo na tela
    await selMod.selectOption("oferta_natal:pt_BR");
    await modalMod.getByTestId("modelo-var-1").fill("Maria Oficial");
    await expect(modalMod.getByTestId("conversa-modelo-bloqueio")).toContainText("consentimento");
    await expect(page.getByTestId("conversa-modelo-enviar")).toBeDisabled();
    await selMod.selectOption("pedido_enviado:pt_BR");
    await expect(modalMod.getByTestId("conversa-modelo-bloqueio")).toHaveCount(0);
    await modalMod.getByTestId("modelo-var-1").fill("Maria Oficial");
    await modalMod.getByTestId("modelo-var-2").fill("9001");
    await expect(modalMod.getByTestId("modelo-oficial-previa")).toContainText("Olá Maria Oficial, o seu pedido 9001 foi enviado.");
    await page.getByTestId("conversa-modelo-enviar").click();
    await expect(page.getByText("Modelo na fila de envio.")).toBeVisible();
    await expect(fio.locator('.cv-bolha[data-direcao="saida"]')).toContainText("o seu pedido 9001 foi enviado");

    // 5b) conversa fora da janela de 24 h: sem consentimento desabilita; com consentimento libera só o modelo
    if (largura <= 900) await fio.getByRole("button", { name: "Voltar à lista" }).click();
    await page.getByTestId("conversa-item").filter({ hasText: "(75) 99999-0404" }).click();
    await expect(fio.getByTestId("conversa-fechada")).toContainText("consentimento ativo");
    await expect(fio.getByTestId("conversa-enviar")).toBeDisabled();
    await expect(fio.getByTestId("conversa-abrir-modelo")).toBeDisabled();

    await api.post("/canais-mensagem/consentimentos", { canal: "whatsapp", contato: "(75) 99999-0404", situacao: "concedido", origem: "formulario" });
    await page.reload();
    await page.getByTestId("conversa-item").filter({ hasText: "(75) 99999-0404" }).click();
    await expect(fio.getByTestId("conversa-fechada")).toContainText("aceita apenas um modelo aprovado");
    await expect(fio.getByTestId("conversa-enviar")).toBeDisabled();
    await expect(fio.getByTestId("conversa-abrir-modelo")).toBeEnabled();
    await fio.getByTestId("conversa-abrir-modelo").click();
    const modalMod2 = page.getByTestId("conversa-modelo-modal");
    await modalMod2.getByTestId("conversa-modelo-select").selectOption("oferta_natal:pt_BR");
    await modalMod2.getByTestId("modelo-var-1").fill("Carlos");
    await expect(modalMod2.getByTestId("modelo-oficial-previa")).toContainText("Olá Carlos! Ofertas de Natal na loja.");
    await page.getByTestId("conversa-modelo-enviar").click();
    await expect(page.getByText("Modelo na fila de envio.")).toBeVisible();
    await expect(fio.locator('.cv-bolha[data-direcao="saida"]').last()).toContainText("Ofertas de Natal");

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
      if (toque) await verificaLayout(page, { formularios: true, conteudo: ".cv-pg" });
    }
    await aplicarTema(page, "light");

    // 5c) sem permissão (só conversas.ver): vê a conversa, mas não vê o botão de modelo nem acessa modelos/envio/uso
    const lojas = (await api.get("/lojas")) as { id: string }[];
    const grupoVer = (await api.post("/grupos-acesso", { nome: "Só Ver Conversas WA", permissoes: ["conversas.ver"] })).id as string;
    const colega = emailUnico("sover-wa", info);
    await api.post("/funcionarios", {
      nome: "Leitor Conversas",
      email: colega,
      lojas: [lojas[0].id],
      horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
      acesso: { permitir: true, grupo_id: grupoVer, senha: SENHA },
    });
    const ctxLeitor = await contextoDoPerfil(browser, info);
    try {
      const pgLeitor = await ctxLeitor.newPage();
      await entrar(pgLeitor, colega, { exato: true, aguardarSaida: true }); // sem esperar, o goto seguinte aborta o login
      await pgLeitor.goto("/vendas/conversas");
      await pgLeitor.getByTestId("conversa-item").filter({ hasText: "Maria Oficial" }).click();
      await expect(pgLeitor.getByTestId("conversa-fio")).toBeVisible();
      await expect(pgLeitor.getByTestId("conversa-abrir-modelo")).toHaveCount(0);
      await expect(pgLeitor.getByTestId("conversa-enviar")).toHaveCount(0);
      const apiLeitor = await apiLogada(pgLeitor.request, colega);
      expect((await apiLeitor.resposta("GET", "/canais-mensagem/whatsapp/oficial/modelos")).status()).toBe(403);
      expect((await apiLeitor.resposta("POST", "/canais-mensagem/whatsapp/oficial/enviar", { contato: "(75) 99999-0101", modelo: "pedido_enviado", variaveis: ["a", "b"] })).status()).toBe(403);
      expect((await apiLeitor.resposta("GET", "/canais-mensagem/whatsapp/oficial/uso")).status()).toBe(403);
    } finally {
      await ctxLeitor.close();
    }

    // 6) WA-T2 — envio do PDF de uma venda com modelo oficial de documento (pedido_pdf) fora da janela
    const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Carlos Pedido", celular: "(75) 99999-0404", email: emailUnico("carlos", info) })).id as string;
    const prod = (await api.post("/produtos", { nome: "Café 500 g", custo: "12,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] })).id as string;
    const venda = (await api.post("/vendas", { cliente_id: cli, data: "2026-12-01", itens: [{ item_id: prod, quantidade: "1" }] })).id as string;
    await page.goto(`/vendas/${venda}`);
    await abrirEnvio(page, info);
    await itemDoMenu(page, info, "enviar-pdf-whatsapp", "PDF pelo WhatsApp da empresa").click();
    const zap = page.getByTestId("zap-modal");
    await expect(zap.getByTestId("modelo-doc-seletor")).toBeVisible();
    await zap.getByTestId("modelo-doc-select").selectOption("pedido_pdf:pt_BR");
    await expect(zap.getByTestId("modelo-var-1")).toHaveValue("Carlos Pedido");
    await expect(zap.getByTestId("modelo-oficial-previa")).toContainText("Olá Carlos Pedido, segue o seu pedido.");
    await expect(zap.getByLabel("Mensagem")).toHaveCount(0);
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
    }
    await aplicarTema(page, "light");
    await page.getByTestId("zap-enviar").click();
    await expect(page.getByText("PDF na fila de envio do WhatsApp.")).toBeVisible();

    // 7) WA-T3 — visão de uso e gasto estimado por categoria em Canais de mensagem (espera a rodada de envio entregar no falso)
    await page.goto("/configuracoes/canais-mensagem");
    const secaoUso = page.getByTestId("wa-oficial-uso-secao");
    await expect(secaoUso).toBeVisible();
    // a Meta cobra na entrega: a estimativa só conta a mensagem com recibo. O falso numera os envios em sequência (wamid.falso-N),
    // e o recibo assinado só alcança as mensagens deste número.
    const recibos = JSON.stringify({
      object: "whatsapp_business_account",
      entry: [
        {
          id: "900800700600",
          changes: [
            {
              field: "messages",
              value: {
                messaging_product: "whatsapp",
                metadata: { display_phone_number: "557599990000", phone_number_id: "100200300100" },
                statuses: Array.from({ length: 500 }, (_, i) => ({ id: `wamid.falso-${i + 1}`, status: "delivered", timestamp: String(Math.floor(Date.now() / 1000)), recipient_id: "5575999990101" })), // data-real: o recibo é de uma mensagem enviada agora
              },
            },
          ],
        },
      ],
    });
    const assinaturaRecibos = "sha256=" + createHmac("sha256", SEGREDO_APP).update(recibos).digest("hex");
    await recarregarAte(
      page,
      async () => {
        const r = await request.post(base + "/v1/publico/whatsapp/oficial", { headers: { "Content-Type": "application/json", "X-Hub-Signature-256": assinaturaRecibos }, data: recibos });
        expect(r.status()).toBe(200);
        await expect(page.getByTestId("wa-uso-resumo")).toContainText("Enviadas: 3", { timeout: 2_000 });
        await expect(page.getByTestId("wa-uso-resumo")).toContainText("US$ 0,0761", { timeout: 2_000 });
      },
      { tentativas: 12, intervalo: 2_500 },
    );
    await expect(page.getByTestId("wa-uso-resumo")).toContainText("US$ 0,0761");
    await expect(page.getByTestId("wa-uso-resumo")).toContainText("Retidas: 1");
    await expect(page.getByTestId("wa-uso-cat-utility")).toContainText("2");
    await expect(page.getByTestId("wa-uso-cat-utility")).toContainText("US$ 0,0136");
    await expect(page.getByTestId("wa-uso-cat-marketing")).toContainText("1");
    await expect(page.getByTestId("wa-uso-cat-marketing")).toContainText("US$ 0,0625");
    await expect(page.getByTestId("wa-uso-cat-service")).toContainText("Não estimado");
    await expect(page.getByTestId("wa-uso-franquia")).toContainText("0 de 1.000");

    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
      if (toque) await verificaLayout(page, { formularios: true, conteudo: ".canais-pg" });
    }
    await aplicarTema(page, "light");

    // intervalo invertido mostra aviso claro sem quebrar a tela
    await page.getByTestId("wa-uso-de").fill("2026-12-31");
    await page.getByTestId("wa-uso-ate").fill("2026-12-01");
    await expect(page.getByTestId("wa-uso-intervalo-erro")).toBeVisible();

    // 8) WA-T2 no boleto: trocar de canal e voltar não pode mostrar um modelo que o envio já não leva
    await api.put(`/lojas/${lojas[0].id}/empresa`, { ...((await api.get(`/lojas/${lojas[0].id}/empresa`)) as Record<string, unknown>), cnpj: "11222333000181" });
    const banco = await contaBancaria(api);
    const forma = await formaDePagamento(api, "boleto");
    const plano = await planoDeContas(api, "receita");
    // api:ok boleto-config: a conta, a forma e a configuração do boleto do banco não têm helper próprio
    await api.put(`/financeiro/contas-bancarias/${banco}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
    await api.put(`/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: banco, emite_boleto: true });
    await api.put(`/financeiro/formas-pagamento/${forma}/boleto`, { conta_bancaria_id: banco, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });
    const pj = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Zap", razao_social: "Comercial Zap Ltda", documento: "11444777000161", celular: "(75) 99999-0404", enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] })).id as string;
    const receber = (await api.post("/financeiro/contas-a-receber", { descricao: "Venda Zap", competencia: "2026-11-01", vencimento: "2027-01-10", valor: "500,00", pessoa_id: pj, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: banco })).id as string;
    const gerou = await api.post("/financeiro/boletos", { lancamento_ids: [receber] });
    expect(gerou.erros, JSON.stringify(gerou.erros)).toEqual([]);
    await page.goto(`/financeiro/contas-a-receber/${receber}`);
    await page.getByRole("button", { name: /Mais ações/ }).first().click();
    await itemAcaoFin(page, info, "enviar-boleto", "Enviar boleto").click();
    const canal = page.getByTestId("enviar-boleto-canal");
    await canal.selectOption("whatsapp");
    const doc = page.getByTestId("modelo-doc-select");
    await doc.selectOption("pedido_pdf:pt_BR");
    await expect(page.getByTestId("modelo-var-1")).toHaveValue("[cliente]");
    await canal.selectOption("email");
    await expect(page.getByTestId("modelo-doc-seletor")).toHaveCount(0);
    await canal.selectOption("whatsapp");
    await expect(doc).toHaveValue("");
    await expect(page.getByTestId("modelo-doc-seletor")).toContainText("sem PDF");
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
    }

    // 9) WA-CLOUD-04: boleto pelo WhatsApp. Sem modelo e fora da janela de 24 h fica retido; com o modelo de documento vai para a fila
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByRole("dialog").getByText(/fora da janela de 24 h/)).toBeVisible();
    await doc.selectOption("pedido_pdf:pt_BR");
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("1 enviado(s)");
    await expect(page.getByTestId("enviar-boleto-resultado")).toContainText("Boleto em PDF na fila do WhatsApp oficial");

    // 10) pedido retido pela fila não consta como enviado no histórico de envios
    const retido = (await api.post(`/vendas/${venda}/enviar-whatsapp`, {})) as { bloqueada: boolean };
    expect(retido.bloqueada).toBe(true);
    await page.goto(`/vendas/${venda}`);
    await secaoDaPagina(page, info, "Envios").click();
    await expect(page.getByTestId("envio-retido")).toContainText("retido, não enviado");
  } finally {
    if (conexaoID) {
      await api.resposta("POST", `/integracoes/conexoes/${conexaoID}/desconectar`, {}).catch(() => undefined);
    }
  }
});
