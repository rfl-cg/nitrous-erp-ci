import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { medirLayout } from "./helpers/layout";
import { painelPronto } from "./helpers/esperas";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";
import { notaNoCelular, situacaoDaNota } from "./helpers/nota-celular";

// X-33: «Autorizada com alerta» (cStat 120, NT 2026.002). Roda em desktop e em todos os perfis de toque (mobile-*.spec.ts).
// API com emissor simulado: "SIMULAR ALERTA" no destinatário faz a SEFAZ simulada autorizar com cStat 120 e dois avisos (xMsg).
// A situação continua «autorizada» (filtros, relatórios, painel); muda o selo e a nota mostra os avisos.

const run = Date.now().toString(36);

const configLoja = configFiscal("Mercado Alerta Ltda", "Mercado Alerta", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test.describe.serial("Fiscal: nota autorizada com alerta da SEFAZ", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let comAlerta: { id: string; numero: number };
  let normal: { id: string; numero: number };
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    const projeto = info.project.name.replace(/[^a-z0-9]/g, "");
    const email = `alerta.${projeto}.${run}@nitrous.test`;
    await cadastrarEmpresa(page, `Mercado Alerta ${projeto} ${run}`, email, { nome: "Admin Alerta" });
    // o painel é carregado sob demanda: sair antes de ele chegar (Vite frio) derruba a importação e vira erro de página
    await painelPronto(page);
    api = await apiLogada(page.request, email);
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    const prod = await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    const natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
    const emitida = async (nome: string) => {
      const n = (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: prod.id, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };
      const e = await api.post(`/fiscal/nfe/${n.id}/emitir`, {});
      expect(e.status).toBe("autorizada");
      return n;
    };
    comAlerta = await emitida("SIMULAR ALERTA Ltda");
    normal = await emitida("Comercial Sem Alerta Ltda");
  });
  // No toque, os alvos da navegação têm de ter 44 px; no mouse (desktop) só valem rolagem e cortes.
  const layout = (toque: boolean) => medirLayout(page, toque ? {} : { navegacao: ".nada-de-alvo" });
  // no celular a lista não tem a coluna do selo: a situação é o texto do fim da linha
  const seloDoAlerta = () => (notaNoCelular(page) ? page.getByTestId("linha-nota-55").filter({ hasText: "SIMULAR ALERTA" }).locator(".cel-situacao") : page.getByTestId(`selo-alerta-${comAlerta.numero}`));
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("lista: o selo «Autorizada com alerta» só na nota com cStat 120, e o filtro Autorizada traz as duas", async ({}, info) => {
    await page.goto("/fiscal/nfe");
    const selo = seloDoAlerta();
    await expect(selo).toBeVisible();
    await expect(selo).toHaveText("Autorizada com alerta");
    await expect(page.getByTestId(`selo-alerta-${normal.numero}`)).toHaveCount(0);
    const linhaNormal = page.getByTestId("linha-nota-55").filter({ hasText: "Comercial Sem Alerta" });
    await expect(linhaNormal).toContainText("Autorizada");
    await expect(linhaNormal).not.toContainText("com alerta");
    const problemas = await layout(info.project.use.hasTouch === true);
    expect(problemas, problemas.join(" | ")).toEqual([]);
    // a situação continua autorizada: o filtro da API traz as duas
    const autorizadas = await api.get("/fiscal/nfe?situacao=autorizada");
    expect(autorizadas.items.map((n: { id: string }) => n.id).sort()).toEqual([comAlerta.id, normal.id].sort());
  });

  test("detalhe: selo no título e os avisos da SEFAZ; a nota sem alerta não mostra o aviso", async ({}, info) => {
    await page.goto(`/fiscal/nfe/${comAlerta.id}`);
    await expect(situacaoDaNota(page)).toContainText("Autorizada com alerta");
    const aviso = page.getByTestId("aviso-alerta-sefaz");
    await expect(aviso).toBeVisible();
    await expect(aviso).toContainText("Autorizada com alerta da SEFAZ");
    await expect(aviso.locator("li")).toHaveText(["Destinatário com pendência cadastral na UF (simulada)", "Confira a inscrição estadual do destinatário (simulada)"]);
    const problemas = await layout(info.project.use.hasTouch === true);
    expect(problemas, problemas.join(" | ")).toEqual([]);

    await page.goto(`/fiscal/nfe/${normal.id}`);
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    await expect(situacaoDaNota(page)).not.toContainText("com alerta");
    await expect(page.getByTestId("aviso-alerta-sefaz")).toHaveCount(0);
  });

  // Conferência visual (regra 11/12): E2E_PRINTS=<pasta> grava lista e detalhe nos temas claro e escuro (no desktop, em 1920 e 1366 px).
  test("prints da lista e do detalhe (opcional, E2E_PRINTS)", async ({}, info) => {
    const pasta = process.env.E2E_PRINTS;
    test.skip(!pasta, "só com E2E_PRINTS");
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const larguras = info.project.use.hasTouch ? [page.viewportSize()?.width ?? 0] : [1920, 1366];
    for (const largura of larguras) {
      if (!info.project.use.hasTouch) await page.setViewportSize({ width: largura, height: 1000 });
      for (const tema of ["light", "dark"]) {
        for (const [nome, url] of [["lista", "/fiscal/nfe"], ["detalhe", `/fiscal/nfe/${comAlerta.id}`]]) {
          // o Shell aplica o tema das preferências salvas (nitrous:prefs): grava antes de abrir a tela
          await page.evaluate((t) => {
            const p = JSON.parse(localStorage.getItem("nitrous:prefs") || "{}");
            localStorage.setItem("nitrous:prefs", JSON.stringify({ ...p, theme: t }));
          }, tema);
          await page.goto(url);
          await expect(page.locator("html")).toHaveAttribute("data-theme", tema);
          await expect(nome === "lista" ? seloDoAlerta() : page.getByTestId("aviso-alerta-sefaz")).toBeVisible();
          await page.screenshot({ path: `${pasta}/${largura}-${tema}-${nome}.png`, fullPage: nome === "detalhe" });
        }
      }
    }
  });
});
