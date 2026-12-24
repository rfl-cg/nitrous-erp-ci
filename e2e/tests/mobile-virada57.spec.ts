import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { CNPJ_DESTINATARIO, destinatarioFiscal } from "./helpers/destinatario";
import { apiLogada, emailUnico, cadastrarEmpresa, entrar } from "./helpers/empresa";
import { configFiscal, enderecoFiscal } from "./helpers/nfse";
import { aplicarTema, emTodasAsLarguras, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// V27-01/V27-02: quem administra os impostos vê, antes da virada de 2027, o que a loja precisa ligar; a regra nova de tributação nasce
// sem as alíquotas de teste de 2026 e a tela diz o que vale em cada ano. Roda no desktop e nos 5 perfis de toque.

const loja = configFiscal("Mercado Virada 57 Ltda", "Mercado Virada 57", undefined, { crt: 3 });

test("virada de 2027: aviso da loja fora de «Emitir» e alíquotas em branco na regra nova", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(180_000));
  const { toque, larguras } = perfil(info);
  const email = emailUnico("v57", info);
  await cadastrarEmpresa(page, "Virada 57", email, { nome: "Admin Virada" });
  const api = await apiLogada(page.request, email);
  await api.put("/fiscal/config", loja);
  // Depois do cadastro: com o relógio parado o código de e-mail da tela de cadastro não destrava.
  await page.clock.setFixedTime(new Date("2026-12-28T12:00:00-03:00"));

  const conferir = async (nome: string) => {
    await emTodasAsLarguras(
      page,
      async ({ width, tema }) => {
        if (toque) await verificaLayout(page, { minimo: 44, formularios: true });
        await page.screenshot({ path: info.outputPath(`${nome}-${width}-${tema}.png`), fullPage: true });
      },
      { larguras, redimensionar: !toque },
    );
    await aplicarTema(page, "light");
  };

  await page.goto("/fiscal/auxiliares?aba=tributacoes");
  const aviso = page.getByTestId("aviso-virada");
  await expect(aviso).toContainText("regime normal");
  // O aviso vem do servidor, que o teste não controla: antes da virada diz o prazo, depois dela diz desde quando é cobrado.
  await expect(aviso).toContainText(/até 31\/12\/2026|desde 1º\/01\/2027/);
  await conferir("tributacoes");

  await page.getByTestId("novo-grupo").click();
  const modal = page.getByRole("dialog");
  await modal.getByRole("tab", { name: "IBS/CBS" }).click();
  await expect(modal.getByTestId("ajuda-aliquotas-ibscbs")).toContainText("2027: CBS 10,4%");
  for (const bloco of ["CBS", "IBS estadual", "IBS municipal"]) await expect(modal.getByLabel(`Configurações do ${bloco}: aliquota`)).toHaveValue("");
  await conferir("regra-nova");
  await modal.getByRole("button", { name: "Cancelar", exact: true }).click();

  await page.goto("/fiscal/auxiliares?aba=configuracoes");
  await expect(page.getByTestId("aviso-virada")).toContainText("mudar para «Emitir»");
  await conferir("configuracoes");
  // Com o aviso na tela, salvar continua funcionando (o aviso é só de leitura e não volta no corpo).
  await page.getByTestId("salvar-config-fiscal").click();
  await expect(page.getByText("Configurações fiscais salvas")).toBeVisible();

  // Ligar o «Emitir» é decisão do administrador; feito isso, o aviso some.
  await api.put("/fiscal/config", { ...loja, ibscbs_modo: "emitir" });
  await page.reload();
  await expect(page.getByTestId("salvar-config-fiscal")).toBeVisible();
  await expect(page.getByTestId("aviso-virada")).toHaveCount(0);
});

test("rascunho de ano anterior abre com a data de agora e diz qual era", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const api = await empresaPorApi(page.request, { prefixo: "v57-rascunho", empresa: "Virada 57 Rascunho", nome: "Admin Virada" }, info);
  await api.put("/fiscal/config", loja);
  const natureza = (await api.get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
  const nota = await api.post("/fiscal/nfe", {
    natureza_id: natureza.id,
    emissao: "2026-12-20T10:00",
    destinatario: destinatarioFiscal("Cliente Exemplo", CNPJ_DESTINATARIO, enderecoFiscal),
    itens: [{ descricao: "Produto da virada", ncm: "10063021", cfop: "5102", unidade: "UN", quantidade: "1", valor_unit: "20.00" }],
  });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.clock.setFixedTime(new Date("2027-01-04T09:30:00-03:00"));
  await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  await expect(page.getByLabel("Data e hora de emissão")).toHaveValue("2027-01-04T09:30");
  await expect(page.getByText(/Era 20\/12\/2026/)).toBeVisible();
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      if (perfil(info).toque) await verificaLayout(page, { minimo: 44, formularios: true });
      await page.screenshot({ path: info.outputPath(`rascunho-${width}-${tema}.png`), fullPage: true });
    },
    { larguras: perfil(info).larguras, redimensionar: !perfil(info).toque },
  );
});
