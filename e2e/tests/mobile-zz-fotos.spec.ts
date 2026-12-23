import { createHash } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { aplicarTema } from "./helpers/layout";
import { SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { assentar, semEsqueleto } from "./helpers/esperas";

const CNPJ = "42407426000104";
const CONSULTA = {
  cnpj: CNPJ, razao_social: "Papelaria Aurora Comercio Ltda", nome_fantasia: "PAPELARIA AURORA", situacao: "ATIVA", cnae: "4761003", email: "contato@aurora.nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
};

for (const [largura, altura, toque, colunas, cel] of [[1366, 768, false, 4, 440], [390, 844, true, 8, 230]] as const) {
  test(`fotos ${largura}`, async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const ctx = await browser.newContext({ baseURL: info.project.use.baseURL, viewport: { width: largura, height: altura }, hasTouch: toque, isMobile: toque, reducedMotion: "reduce", locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
    const p = await ctx.newPage();
    await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: CONSULTA }));
    const fotos: Record<string, [string, Buffer][]> = { light: [], dark: [] };
    const foto = async (nome: string) => {
      await assentar(p);
      await semEsqueleto(p);
      await expect(p.locator(".cfg-spin, [aria-busy=true]")).toHaveCount(0);
      for (const tema of ["dark", "light"]) {
        await aplicarTema(p, tema);
        fotos[tema].push([nome, await p.screenshot({ animations: "disabled" })]);
      }
    };
    const titulo = (t: string | RegExp) => expect(p.getByRole("heading", { level: 1, name: t })).toBeVisible();
    const clicar = (id: string) => p.getByTestId(id).click();

    await p.goto("/cadastro");
    await p.getByLabel("Nome da empresa").fill("Aurora Fotos");
    await p.getByLabel("Seu nome").fill("Marina Fotos");
    await p.getByLabel("E-mail").fill(`fotos.${largura}.${info.project.name}.${Date.now()}@nitrous.test`);
    await p.getByLabel("Senha").fill(SENHA);
    await criarContaConfirmada(p);
    await titulo(/^Olá, Marina/); await foto("1 ola");
    await clicar("cfg-continuar");
    await p.getByTestId("cfg-cnpj").fill(CNPJ);
    await clicar("cfg-buscar-cnpj");
    await expect(p.getByTestId("cfg-auto-4")).toBeVisible(); await foto("2 cnpj");
    await clicar("cfg-continuar");
    await clicar("cfg-seg-varejo"); await foto("3 segmento");
    await clicar("cfg-continuar");
    await expect(p.getByTestId("cfg-loja-principal")).toBeVisible(); await foto("4 lojas");
    await clicar("cfg-continuar");
    await titulo("A cara da empresa"); await foto("5 marca");
    await clicar("cfg-pular");
    await titulo("Trazer seus dados"); await clicar("cfg-origem-planilhas"); await foto("6 dados");
    await clicar("cfg-pular");
    await titulo("Como você recebe?"); await expect(p.getByTestId("cfg-formas")).toBeVisible(); await foto("7 receber");
    await clicar("cfg-pular");
    await titulo("Vamos emitir notas?"); await foto("8 notas");
    await clicar("cfg-pular-passo");
    await titulo("Quem trabalha com você?");
    await p.getByTestId("cfg-conv-nome").fill("Bruno Souza");
    await p.getByTestId("cfg-conv-email").fill(`bruno.${largura}.${info.project.name}.${Date.now()}@nitrous.test`);
    await p.getByTestId("cfg-conv-grupo").selectOption({ label: "Vendedor" });
    await clicar("cfg-conv-enviar");
    await expect(p.getByTestId("cfg-enviados")).toContainText("Bruno"); await foto("9 equipe");
    await clicar("cfg-continuar");
    await titulo("Conectar seus canais"); await foto("10 conectar");
    await clicar("cfg-pular");
    await titulo("Proteja sua conta"); await foto("11 proteger");
    await clicar("cfg-pular");
    await titulo("O Nitrous no seu bolso"); await foto("12 bolso");
    await clicar("cfg-pular");
    await titulo("Quatro coisas que fazem diferença"); await foto("13 tour");
    await clicar("cfg-pular");
    await titulo("Tudo pronto, Marina!"); await foto("14 pronto");
    await p.goto("/configurar?passo=retomar");
    await titulo(/^Bem-vindo de volta/); await foto("retomar");
    await clicar("cfg-agora-nao");
    await expect(p.getByTestId("pn-continuar")).toBeVisible(); await foto("inicio");

    const folha = await ctx.browser()!.newPage({ viewport: { width: colunas * (cel + 8) + 8, height: 600 } });
    for (const tema of ["light", "dark"]) {
      await folha.setContent(`<body style="margin:0;padding:4px;background:#e11;display:flex;flex-wrap:wrap;gap:8px;font:14px sans-serif">${fotos[tema].map(([n, b]) => `<figure style="margin:0;width:${cel}px;background:#fff"><figcaption>${n}</figcaption><img style="width:100%;display:block" src="data:image/png;base64,${b.toString("base64")}"></figure>`).join("")}</body>`);
      const imagem = await folha.screenshot({ fullPage: true });
      console.log(`FOLHA ${largura} ${tema} ${createHash("sha1").update(imagem).digest("hex")}`);
      await info.attach(`folha-${largura}-${tema}`, { body: imagem, contentType: "image/png" });
    }
    await folha.close();
    await ctx.close();
    expect(0, "fotos: falha de propósito, para o relatório subir").toBe(1);
  });
}
