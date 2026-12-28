import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("configura regime e atividade do Simples e confere o resumo da NF-e", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    await cadastrarEmpresa(page, "Fiscal Simples RTC", `simples-rtc.${crypto.randomUUID()}@nitrous.test`, { nome: "Admin fiscal" });
    await page.goto("/fiscal/auxiliares?aba=configuracoes");

    const crt = page.getByLabel("Regime tributário", { exact: true });
    const regime = page.getByLabel("Regime do IBS/CBS", { exact: true });
    const opcoesRegime = () => regime.locator("option").evaluateAll((opcoes) => opcoes.map((o) => (o as HTMLOptionElement).value));
    const atividade = page.getByLabel("Atividade do Simples", { exact: true });
    const aviso = page.getByText(/^Não informado: as notas são emitidas sem/);
    const dicaAtividade = page.getByText("Incluído em cada item da NF-e e da NFC-e emitidas a partir de 14/12/2026.", { exact: true });
    const dicaRegimeSimples = page.getByText("Altere apenas se o contador confirmar que a empresa optou por recolher o IBS e a CBS fora do Simples. Aplica-se à NF-e e à NFC-e.", { exact: true });
    const ajuda = page.locator("summary", { hasText: "Descrição das opções" });
    const salvar = async (status: number) => {
      const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT");
      await page.getByTestId("salvar-config-fiscal").click();
      const r = await resposta;
      expect(r.status(), await r.text()).toBe(status);
      return r;
    };

    await expect(dicaRegimeSimples).toBeVisible();
    await expect(dicaAtividade).toBeHidden();
    await ajuda.click();
    await expect(page.getByText("03 e 04 · Zona Franca de Manaus", { exact: true })).toBeVisible();
    await emTodasAsLarguras(page, async ({ width }) => {
      await expect(aviso).toBeVisible();
      const grade = await regime.evaluate((el) => getComputedStyle(el.closest(".fgrid")!).gridTemplateColumns.split(" ").length);
      expect(grade).toBe(isMobile || hasTouch || width < 768 ? 1 : 4);
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      const medidas = await regime.evaluate((el) => {
        const box = el.getBoundingClientRect();
        return { left: box.left, right: box.right, height: box.height, fonte: parseFloat(getComputedStyle(el).fontSize) };
      });
      expect(medidas.left).toBeGreaterThanOrEqual(0);
      expect(medidas.right).toBeLessThanOrEqual(width);
      if (isMobile || hasTouch) {
        conferirAlturaDeToque(medidas.height);
        expect(medidas.fonte).toBeGreaterThanOrEqual(16);
        conferirAlturaDeToque((await ajuda.boundingBox())!.height);
      }
      const cor = await aviso.evaluate((el) => {
        const ref = document.createElement("span");
        ref.style.color = "var(--warning)";
        el.appendChild(ref);
        const igual = getComputedStyle(el).color === getComputedStyle(ref).color;
        ref.remove();
        return igual;
      });
      expect(cor).toBe(true);
    }, { larguras: hasTouch ? [page.viewportSize()!.width] : [1366, 1920], altura: "atual" });

    await expect.poll(opcoesRegime).toEqual(["0", "1"]);
    await crt.selectOption("2");
    await expect(dicaRegimeSimples).toBeVisible();
    await expect(atividade).toBeVisible();
    await expect.poll(opcoesRegime).toEqual(["0", "1"]);
    await crt.selectOption("1");
    await regime.selectOption("1");
    await atividade.selectOption("01");
    await expect(dicaAtividade).toBeVisible();
    await expect(aviso).toBeHidden();
    await salvar(200);
    await page.reload();
    await expect(regime).toHaveValue("1");
    await expect(atividade).toHaveValue("01");

    await atividade.selectOption({ label: "Não informado" });
    await expect(aviso).toBeVisible();
    await expect(dicaAtividade).toBeHidden();
    const limpa = await salvar(200);
    expect(await limpa.json()).not.toHaveProperty("atividade_sn");
    await page.reload();
    await expect(atividade).toHaveValue("");
    // Emitir o IBS/CBS do Simples exige a atividade gravada: o erro aparece no próprio campo (revisão da X-30b).
    await regime.selectOption("0");
    await page.getByLabel("Alíquota efetiva do IBS no Simples Nacional").fill("0.5");
    await page.getByLabel("Alíquota efetiva da CBS no Simples Nacional").fill("1.2");
    await page.getByLabel("IBS e CBS nas notas").selectOption("emitir");
    await salvar(422);
    await expect(atividade).toHaveAttribute("aria-invalid", "true");
    await expect(atividade.locator("..")).toContainText("registre a atividade do Simples");
    await page.getByLabel("IBS e CBS nas notas").selectOption("informativo");
    await page.getByLabel("Alíquota efetiva do IBS no Simples Nacional").fill("");
    await page.getByLabel("Alíquota efetiva da CBS no Simples Nacional").fill("");
    await regime.selectOption("1");

    await crt.selectOption("3");
    await expect(regime).toHaveAttribute("aria-invalid", "true");
    await expect(regime.locator("..")).toContainText("aplica-se apenas ao CRT 1 ou 2");
    await expect(atividade).toBeHidden();
    await expect(page.getByText("IBS do Simples (PGDAS), %")).toBeHidden();
    await regime.selectOption("0");
    await expect.poll(opcoesRegime).toEqual(["0", "2", "3", "4"]);
    await expect(page.getByText("Apenas para empresa que solicitou a opção pelo Simples e aguarda a resposta da Receita. Em caso de dúvida, mantenha o padrão.", { exact: true })).toBeVisible();
    await expect(dicaRegimeSimples).toBeHidden();
    for (const codigo of ["2", "3", "4"]) {
      await regime.selectOption(codigo);
      await expect(atividade).toBeVisible();
    }
    await regime.selectOption("2");
    await page.getByLabel("IBS e CBS nas notas").selectOption("emitir");
    await salvar(422);
    await expect(regime.locator("..")).toContainText("o Nitrous ainda não gera");
    await expect(atividade).toHaveAttribute("aria-invalid", "false");

    await page.getByLabel("IBS e CBS nas notas").selectOption("informativo");
    await atividade.selectOption({ label: "90 · Operações não tributáveis (devolução, transferência, remessa)" });
    await salvar(200);
    await page.goto("/fiscal/auxiliares?etapas=1");
    const proximo = page.getByTestId("assistente-proximo");
    for (let i = 0; i < 7; i++) await proximo.click();
    const resumo = page.getByTestId("revisao-nfe");
    await expect(resumo).toContainText("2 · Simples pendente, sem regime regular");
    await expect(resumo.getByText("90 · Operações não tributáveis", { exact: true })).toBeVisible();
  } finally {
    await ctx.close();
  }
});
