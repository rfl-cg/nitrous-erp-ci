import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { CNPJ_DESTINATARIO, destinatarioFiscal } from "./helpers/destinatario";
import { CNPJ_LOJA, configFiscal, enderecoFiscal } from "./helpers/nfse";
import { emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("imprime os tributos do XML autorizado na NF-e e na NFC-e", async ({ browser, isMobile, hasTouch, viewport, baseURL }, info) => {
  // Emite os dois modelos, abre a impressão de cada um e gera um PDF A4 no desktop.
  test.setTimeout(TEMPO.outro(90_000));
  const publica = await browser.newPage({
    baseURL: process.env.E2E_PWA_URL ?? baseURL,
    isMobile, hasTouch, viewport, serviceWorkers: "block",
  });
  try {
    const api = await empresaPorApi(publica.request, { prefixo: "danfe-rtc", empresa: "Mercado RTC", nome: "Admin RTC" }, info);

    const [loja] = await api.chamar("GET", "/lojas");
    const [tabela] = await api.chamar("GET", "/tabelas-preco");
    const unidade = (await api.chamar("GET", "/unidades")).find((u: { sigla: string }) => u.sigla === "UN");
    const natureza = (await api.chamar("GET", "/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    await api.chamar("PUT", "/fiscal/config", { ...configFiscal("Mercado RTC Ltda", "Mercado RTC", CNPJ_LOJA, { crt: 3 }), ibscbs_modo: "emitir" });
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidade.id, custo: "10,00",
      precos: [{ tabela_id: tabela.id, valor: "20,00" }], lojas: [{ loja_id: loja.id, atual: "10" }],
    });
    const grupo = await api.chamar("POST", "/fiscal/tributacoes", {
      nome: "Tributação RTC",
      regras: [{
        ufs: [], icms: { situacao: "00", origem: 0, aliquota: "18" },
        ipi: { situacao: "" }, pis: { situacao: "49" }, cofins: { situacao: "49" },
        ibscbs: { situacao: "000", classificacao: "000001", cbs: {}, ibs_estadual: {}, ibs_municipal: {} },
      }],
    });
    for (const modelo of ["nfe", "nfce"]) {
      const rascunho = await api.chamar("POST", `/fiscal/${modelo}`, {
        natureza_id: natureza.id,
        ...(modelo === "nfe" && {
          destinatario: destinatarioFiscal("Cliente Exemplo", CNPJ_DESTINATARIO, enderecoFiscal),
        }),
        itens: [{ item_id: produto.id, grupo_id: grupo.id, quantidade: "1", valor_unit: "20,00" }],
        ...(modelo === "nfce" && { pagamentos: [{ meio: "01", valor: "20,00" }] }),
      });
      const nota = await api.chamar("POST", `/fiscal/${modelo}/${rascunho.id}/emitir`);
      expect(nota.status, nota.motivo).toBe("autorizada");
      await publica.goto(`/nfe/danfe/${nota.token}`, { waitUntil: "commit" });
      const doc = publica.getByTestId(modelo === "nfe" ? "danfe-a4" : "danfe-cupom");
      await expect(doc).toBeVisible({ timeout: 25_000 });
      await expect(doc).toContainText("Valor do IBS UF");
      await expect(doc).toContainText("Valor do IBS Município");
      await expect(doc).toContainText("Valor da CBS");
      if (modelo === "nfe") {
        await expect(doc.getByRole("heading", { name: "Total do IBS/CBS/IS" })).toBeVisible();
        await expect(doc.getByRole("heading", { name: /^Total do (ICMS\/IPI|IBS\/CBS\/IS)$/ })).toHaveText([
          "Total do ICMS/IPI", "Total do IBS/CBS/IS",
        ]);
        await expect(doc.getByText("cClassTrib 000001")).toBeVisible();
        // a alíquota é a do ano em que a nota saiu (a API diz qual entrou no XML)
        const emitida = await api.chamar("GET", `/fiscal/${modelo}/${rascunho.id}`);
        const cbs = Number(emitida.itens[0].impostos.ibscbs.cbs.aliquota).toFixed(2).replace(".", ",");
        await expect(doc.getByText(`CBS ${cbs}%`)).toBeVisible();
        await expect(doc.getByText("Valor do Imposto Seletivo").locator("+ dd")).toBeEmpty();
        await expect(doc.getByText("Código do Regime Tributário").locator("+ dd")).toHaveText("3");
      } else {
        await expect(doc.getByText("Valor do Imposto Seletivo")).toHaveCount(0);
      }
      await emTodasAsLarguras(publica, async () => {
        await expect(doc).toBeVisible();
        expect(await doc.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
      }, { larguras: hasTouch ? [viewport!.width] : [1920, 1366], altura: viewport?.height ?? 900 });
      await publica.emulateMedia({ media: "print" });
      await expect(doc.getByText("Valor da CBS")).toBeVisible();
      if (!hasTouch && modelo === "nfe") {
        const pdf = await publica.pdf({ preferCSSPageSize: true });
        expect(pdf.toString("latin1")).toMatch(/\/Type\s*\/Pages[\s\S]*?\/Count 1\b/);
      }
      await publica.emulateMedia({ media: "screen" });

      // O emissor simulado ainda não gera IS. Complementa a resposta real do DANFE
      // para conferir a mesma renderização quando o XML já traz o imposto.
      const respostaDanfe = `**/publico/notas/${nota.token}/danfe`;
      await publica.route(respostaDanfe, async (rota) => {
        const resposta = await rota.fetch();
        const dados = await resposta.json();
        dados.rtc.is = "10.00";
        Object.assign(dados.itens[0].rtc, { base_is: "200.00", aliq_is: "5.00", is: "10.00" });
        await rota.fulfill({ response: resposta, json: dados });
      });
      await publica.reload({ waitUntil: "commit" });
      const seletivo = doc.getByText("Valor do Imposto Seletivo");
      await expect(seletivo).toBeVisible({ timeout: 25_000 });
      await expect(seletivo.locator(modelo === "nfe" ? "+ dd" : "+ span")).toContainText("10,00");
      if (modelo === "nfe") {
        await expect(doc.getByText("IS 5,00%", { exact: true })).toBeVisible();
      }
      await publica.unroute(respostaDanfe);
    }
  } finally {
    await publica.close();
  }
});
