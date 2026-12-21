import { compacta, competenciaAtual, diaDoMes, fimDoMes, hoje, somarDias } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type Page } from "@playwright/test";
import { LIMITE_INFERIOR_TOQUE, medirLayout } from "./helpers/layout";
import { contaBancaria } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

for (const larguraDesktop of [1920, 1366]) {
  test(`conferência visual das telas recentes (${larguraDesktop === 1920 ? "perfil padrão" : "computador a 1366 px"})`, async ({ browser }, info) => {
    const { baseURL, viewport, hasTouch, isMobile, deviceScaleFactor, locale, timezoneId } = info.project.use;
    test.skip(!!hasTouch && larguraDesktop !== 1920, "O tamanho no toque vem do perfil.");
    test.setTimeout(TEMPO.fluxoLongo);
    const janela = hasTouch ? viewport! : { width: larguraDesktop, height: larguraDesktop === 1920 ? 1080 : 768 };
    // Na CI a prévia usa o build final e evita recompilar os chunks em cada perfil.
    const page = await browser.newPage({
      baseURL: process.env.E2E_PWA_URL ?? baseURL,
      viewport: janela, hasTouch, isMobile, deviceScaleFactor, locale, timezoneId, reducedMotion: "reduce",
      serviceWorkers: "block",
    });
    page.setDefaultTimeout(25_000);
    try {
      const { cabecalho: headers, get, post } = await empresaPorApi(page.request, { prefixo: "visual", empresa: "Conferência visual", nome: "Operador Visual", verificarGet: true }, info);
      const loja = (await get("/lojas"))[0].id;
      const lojaNorte = (await post("/lojas", { nome: "Loja Norte" })).id;
      const { id } = await post("/produtos", {
        nome: "Suco de laranja integral", custo: "6,50", valor_venda: "10,90",
        lojas: [{ loja_id: loja, atual: "0", minimo: "10", maximo: "100" }],
        controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
      });
      await post("/custos-estoque/reavaliacoes", { item_id: id, loja_id: loja, custo: "6.50", motivo: "Conferência visual" });
      await post("/custos-estoque/reavaliacoes", { item_id: id, loja_id: lojaNorte, custo: "6.90", motivo: "Conferência visual" });
      const validade = somarDias(hoje(), 12);
      await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: id, quantidade: "12", lote: "VIS-01", validade }] });
      await post("/ajustes-estoque", { tipo: "saida", itens: [{ item_id: id, quantidade: "3", lote: "VIS-01" }] });
      await expect.poll(async () => (await get("/notificacoes/nao-lidas")).nao_lidas, { timeout: 40_000 }).toBeGreaterThan(0);

      const conta = await contaBancaria({ get });
      const ofx = [
        "OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nSECURITY:NONE\nENCODING:USASCII\nCHARSET:1252\nCOMPRESSION:NONE\nOLDFILEUID:NONE\nNEWFILEUID:NONE\n",
        "<OFX><BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STMTRS><CURDEF>BRL",
        "<BANKACCTFROM><BANKID>0999<ACCTID>56789<ACCTTYPE>CHECKING</BANKACCTFROM>",
        `<BANKTRANLIST><DTSTART>${compacta(diaDoMes(1))}<DTEND>${compacta(fimDoMes())}`,
        `<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>${compacta(diaDoMes(9))}000000<TRNAMT>-34.50<FITID>VIS01<MEMO>TARIFA PACOTE DE SERVICOS</STMTTRN>`,
        `<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>${compacta(diaDoMes(12))}000000<TRNAMT>99.50<FITID>VIS02<MEMO>PIX RECEBIDO</STMTTRN>`,
        `</BANKTRANLIST><LEDGERBAL><BALAMT>65.00<DTASOF>${compacta(fimDoMes())}</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`,
      ].join("\n");
      const extrato = await page.request.post("/v1/financeiro/extratos", {
        headers, multipart: { conta_id: conta, arquivo: { name: "visual.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(ofx) } },
      });
      expect(extrato.ok(), await extrato.text()).toBeTruthy();
      const { extrato_id } = await extrato.json();

      const { chave } = await post("/chaves-api", { nome: "Agente de teste", escopos: ["mcp:read", "mcp:write"] });
      const pedido = await page.request.post("/mcp", {
        headers: { Authorization: `Bearer ${chave}`, Accept: "application/json, text/event-stream" },
        data: {
          jsonrpc: "2.0", id: 1, method: "tools/call",
          params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Cliente de teste", justificativa_pedido: "Cadastro solicitado para o próximo pedido." } },
        },
      });
      expect(await pedido.text()).toContain("aguardando_aprovacao");

      // O cadastro via page.request compartilha o cookie de sessão com a página.
      await page.goto("/", { waitUntil: "domcontentloaded" });
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Operador", { timeout: 45_000 });

      const telas: { nome: string; rota: string; pronta: (p: Page) => Promise<void> }[] = [
        { nome: "aprovacoes-mcp", rota: "/configuracoes/aprovacoes-mcp", pronta: (p) => expect(p.locator(".am-item")).toBeVisible() },
        { nome: "aprovacoes-regras", rota: "/configuracoes/aprovacoes-mcp?aba=regras", pronta: (p) => expect(p.getByLabel("Horas até expirar")).toBeVisible() },
        { nome: "embalagens", rota: `/itens/produtos/${id}/editar`, pronta: async (p) => {
          await p.getByTestId("emb-adicionar").click();
          await expect(p.getByRole("dialog", { name: "Nova embalagem" })).toBeVisible();
        } },
        { nome: "custo-loja", rota: "/estoque/custos", pronta: (p) => expect(p.getByTestId("resumo-custos")).toBeVisible() },
        { nome: "conciliacao-lote", rota: `/financeiro/conciliacao/${extrato_id}`, pronta: (p) => expect(p.getByTestId("lote-barra")).toBeVisible() },
        { nome: "sino", rota: "/notificacoes", pronta: async (p) => {
          await p.getByTestId("sino").click();
          await expect(p.getByTestId("sino-aviso").first()).toBeVisible();
        } },
        { nome: "webhooks", rota: "/configuracoes/webhooks", pronta: async (p) => {
          await p.getByTestId("webhook-novo").click();
          await expect(p.getByTestId("webhook-form")).toBeVisible();
        } },
        { nome: "lote-validade", rota: "/estoque/lotes", pronta: (p) => expect(p.getByText("VIS-01").first()).toBeVisible() },
        { nome: "campo", rota: "/campo", pronta: (p) => expect(p.getByTestId("campo-produto").filter({ hasText: "Suco de laranja integral" })).toBeVisible() },
      ];

      for (const tema of ["light", "dark"]) {
        await page.evaluate((theme) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme })), tema);
        for (const tela of telas) {
          await test.step(`${tela.nome} em ${janela.width} px (${tema})`, async () => {
            await page.goto(tela.rota, { waitUntil: "domcontentloaded" });
            await tela.pronta(page);
            await expect(page.locator("html")).toHaveAttribute("data-theme", tema);
            await page.screenshot({ path: info.outputPath(`${tela.nome}-${janela.width}-${tema}.png`), animations: "disabled", scale: "css" });
            const problemas = await medirLayout(page, {
              minimo: hasTouch ? 44 : 0,
              navegacao: ".top, .cp-top, .cp-fbar, .cp-prod, .cp-chips, .cp-gh, .sino-painel, .conc-bar, .am-filtros, .am-regra, .am-fila .btn, .custo-tabela .btn, .wh-eventos-form > input, [role=dialog] .btn, .page .actions .btn",
              formularios: true,
              conteudo: ":is(main, [role=dialog]) :is(h1, h2, h3, p, label, .cartao-campo)",
            });
            if (hasTouch) {
              problemas.push(...await page.locator(".wh-form .wh-ck:visible, .linha-sel:visible").evaluateAll((alvos, limite) =>
                alvos.flatMap((alvo) => {
                  const { width, height } = alvo.getBoundingClientRect();
                  return width <= limite || height <= limite
                    ? [`alvo pequeno: ${alvo.textContent?.trim() || "Marcar linha"} (${Math.round(width)}×${Math.round(height)})`]
                    : [];
                }), LIMITE_INFERIOR_TOQUE,
              ));
              if (janela.width >= 768 && tela.nome === "aprovacoes-mcp") {
                await expect.soft(page.getByTestId("am-revisar")).toBeInViewport({ ratio: 1 });
              }
              if (janela.width >= 768 && tela.nome === "custo-loja") {
                await expect.soft(page.getByRole("link", { name: /^Histórico de custo de/ })).toBeInViewport({ ratio: 1 });
              }
            }
            if (janela.width < 768) {
              if (tela.nome === "sino") {
                const abasCabem = await page.getByRole("tablist", { name: "Filtrar avisos" }).evaluate((el) => el.scrollWidth <= el.clientWidth + 1);
                expect.soft(abasCabem, "Os filtros do sino cabem na folha").toBe(true);
              }
              problemas.push(...await page.locator("input:visible, select:visible, textarea:visible").evaluateAll((campos) =>
                campos.filter((campo) => !campo.matches("[type=checkbox], [type=radio], [type=file], [type=range], [aria-hidden=true]") &&
                  !campo.closest("[inert], [aria-hidden=true]") && parseFloat(getComputedStyle(campo).fontSize) < 16)
                  .map((campo) => `fonte menor que 16 px: ${campo.getAttribute("aria-label") || campo.id || campo.outerHTML.slice(0, 90)}`),
              ));
            }
            expect.soft(problemas, tela.nome).toEqual([]);
          });
        }
      }
    } finally {
      await page.close();
    }
  });
}
