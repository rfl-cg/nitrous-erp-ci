import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

const A = "50200200000166";
const receita = {
  cnpj: A, razao_social: "COMERCIAL DE MATERIAIS DE CONSTRUCAO E ACABAMENTOS DO RECONCAVO BAIANO LTDA", nome_fantasia: "LOJA RECONCAVO", situacao: "ATIVA", cnae: "4761003", email: "", telefone: "",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
};

test("fotos", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const info = test.info();
  await page.context().route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: receita }));
  const email = emailUnico("fotos62b", info);
  await cadastrarEmpresa(page, "Fotos", email);
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cli = await (await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PJ", nome: "Gravado", razao_social: "Gravado Ltda" } })).json();
  const base = page.viewportSize()!.width;
  const larguras = !isMobile && base > 1100 ? [1920, 1366] : [base];
  for (const w of larguras) { // roteiro:larguras:ok fotos temporárias
    if (larguras.length > 1) await page.setViewportSize({ width: w, height: w === 1920 ? 1080 : 768 });
    for (const tema of ["light", "dark"] as const) {
      const foto = async (nome: string) => {
        await page.emulateMedia({ reducedMotion: "reduce", colorScheme: tema });
        await aplicarTema(page, tema);
        await semRolagemLateral(page, { mensagem: `${nome} ${w} ${tema}` });
        await info.attach(`${info.project.name}-${w}-${tema}-${nome}`, { body: await page.screenshot({ animations: "disabled" }), contentType: "image/png" });
      };
      await page.emulateMedia({ reducedMotion: "reduce", colorScheme: tema });
      await page.goto("/configurar?passo=lojas");
      await aplicarTema(page, tema);
      await page.getByTestId("cfg-add-loja").click();
      await page.getByTestId("cfg-nova-cnpj").fill(A);
      await expect(page.getByTestId("cfg-nova-auto-2")).toContainText("Salvador");
      await foto("lojas");
      await page.getByTestId("cfg-nova-nome").focus();
      await foto("lojas-nome");
      await page.getByTestId("cfg-continuar").scrollIntoViewIfNeeded();
      await page.mouse.wheel(0, 2000);
      await foto("lojas-fim");
      await page.goto(`/cadastros/clientes/${cli.id}/editar`);
      await aplicarTema(page, tema);
      await page.getByTestId("documento").fill(A);
      await expect(page.getByTestId("cnpj-status")).toContainText("mantidos");
      await page.getByTestId("documento").blur();
      await page.getByTestId("documento").scrollIntoViewIfNeeded();
      await foto("cliente");
    }
  }
  throw new Error("de propósito: só assim o espelho guarda as fotos");
});
