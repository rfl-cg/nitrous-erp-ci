// Regra `login` do corredor de roteiros (TEST-70): entrar pela tela mora em e2e/tests/helpers/empresa.ts (`entrar(página, mail, { senha?, exato?, aguardarSaida?, titulo? })`).
// Eram 88 blocos em 86 specs repetindo as 4 linhas (`goto("/login")`, E-mail, Senha, botão «Entrar») e, depois delas, a conferência do título ou `not.toHaveURL(/login/)`:
// se a tela de login ganhasse um passo (como o «Criar conta» ganhou o `fazerDepois`), eram 86 arquivos a editar.
// Reprova (fora do dono): o clique no botão `getByRole("button", { name: "Entrar"` (ou `name: /entrar/i`, `/Entrar/`: TEST-73) com `getByLabel("Senha"` e `goto("/login")` nas 8 linhas anteriores (o roteiro inteiro, em qualquer ordem).
// Não reprova: conferir que o botão existe (`toBeVisible`), o `getByRole("link", { name: "Entrar" })`, o login do OAuth (sem `goto("/login")`) nem o clique sem o roteiro à volta.
// Exceção: `// roteiro:login:ok motivo` na linha do clique ou na de cima, onde o spec testa o login em si (erro de senha, espera pela resposta de /v1/auth/login).
import { tira } from "../varredor.mjs";

export const nome = "login";
export const liberacao = /\/\/\s*roteiro:login:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/empresa.ts"];
export const orientacao = "Use entrar(página, mail, { senha, exato, aguardarSaida, titulo }) de ./helpers/empresa; o clique em «Entrar» com goto(\"/login\") e a senha só moram lá.";

const CLIQUE = /\.getByRole\(\s*"button"\s*,\s*\{\s*name\s*:\s*(?:"Entrar"|\/[Ee]ntrar\/i?)/;
const SENHA = /\.getByLabel\(\s*"Senha"/;
const IR = /\.goto\(\s*["'`]\/login["'`]/;
const JANELA = 8;

/** Achados: o clique em «Entrar» com `goto("/login")` e o rótulo «Senha» nas 8 linhas anteriores: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const ls = tira(fonte, { manterRegex: true }).split("\n");
  const achados = [];
  ls.forEach((l, i) => {
    if (!CLIQUE.test(l)) return;
    const antes = ls.slice(Math.max(0, i - JANELA), i + 1);
    if (antes.some((x) => SENHA.test(x)) && antes.some((x) => IR.test(x))) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
