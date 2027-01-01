import { createServer, request as pedir, type Server } from "node:http";
import { expect, test } from "@playwright/test";
import { cadastrarEmpresaNova } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// SESSAO-CAMPO: recarregar ou sair da página enquanto a renovação da sessão está no ar. O servidor já trocou o token; se o navegador
// cancelar o pedido, fica com o antigo e, passada a janela de graça (20 s), a reapresentação revoga a família inteira. Um repasse na
// frente da web segura a resposta, para a página sair dela em um momento certo (com `page.route` o Set-Cookie não passa pelo navegador).

test("sessão: sair da página com a renovação no ar ainda grava o cookie novo", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const alvo = new URL(info.project.use.baseURL!);
  let segurar = false;
  let atendido!: () => void;
  let soltar!: () => void;
  const chegou = new Promise<void>((ok) => (atendido = ok));
  const solto = new Promise<void>((ok) => (soltar = ok));
  const repasse: Server = createServer((req, res) => {
    const acima = pedir({ host: alvo.hostname, port: alvo.port, method: req.method, path: req.url, headers: req.headers }, (r) => {
      const entregar = () => {
        res.writeHead(r.statusCode!, r.headers);
        r.pipe(res);
      };
      if (!segurar || req.url !== "/v1/auth/refresh") return entregar();
      segurar = false;
      atendido();
      void solto.then(entregar);
    });
    acima.on("error", () => res.destroy());
    req.pipe(acima);
  });
  await new Promise<void>((ok) => repasse.listen(0, "127.0.0.1", ok));
  const ctx = await contextoDoPerfil(browser, info, { baseURL: `http://127.0.0.1:${(repasse.address() as { port: number }).port}` });
  try {
    const p = await ctx.newPage();
    await cadastrarEmpresaNova(p, "Sessao Abortada", "sessao");
    const cookie = async () => (await ctx.cookies()).find((c) => c.name === "nitrous_refresh")?.value;
    await p.reload();
    await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");
    const antes = await cookie();
    expect(antes).toBeTruthy();

    segurar = true;
    await p.reload({ waitUntil: "commit" });
    await chegou; // o servidor já trocou o token; a resposta está presa no repasse
    await p.goto("about:blank");
    soltar();
    await expect.poll(cookie).not.toBe(antes);

    await p.goto("/");
    await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");
    await expect(p).not.toHaveURL(/\/login/);
  } finally {
    soltar();
    await ctx.close();
    repasse.closeAllConnections();
    repasse.close();
  }
});
