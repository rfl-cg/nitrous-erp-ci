#!/usr/bin/env node
// Guarda do UX-75: o `Field` de ui/ui.tsx é, por padrão, um `<label>`, que nomeia o PRIMEIRO controle de dentro e o aciona no
// clique do título. Com um botão lá dentro (o nome escolhido com o «X», os chips da equipe, um seletor de botões), clicar no
// título apertava o botão (limpava a escolha, marcava um colega) e o leitor de tela lia o título como nome dele. Regras:
// - `Field` sem `como`: só controles (input/select/textarea e os nossos), HTML sem `button`/`label`, ícones do Phosphor, os
//   componentes sem botão de `INERTES` e, DEPOIS de um controle, a faixa «Tentar de novo» (`Erro…`). Componente desconhecido
//   reprova: se não tem botão, entra em `INERTES`; se tem, o campo leva `como`.
// - `Field como="div|grupo"`: o título não nomeia o que está dentro, então todo input/select/textarea (menos caixa de marcar
//   dentro do seu `<label>`) precisa de `aria-label`, `aria-labelledby` ou `id`.
// Sem teto.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, fimDaTag, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
// EmailInput e SenhaInput têm botão junto (o olho, a lista), mas o `<input>` vem primeiro (o clique no título vai para ele) e
// se nomeia só pelo título (`useAriaDeCampoComBotao`): valem como controle. SelectBusca segue o mesmo molde (o campo vem antes
// das opções; no toque é um botão, e o clique no título não o aperta).
const CONTROLES = new Set(["EmailInput", "SenhaInput", "input", "select", "textarea", "Input", "Select", "Textarea", "InputInteiro", "InputDecimal", "CidadeInput", "ValeCodigo", "Switch", "ValorCampoExtra", "SelectBusca"]);
const PRECISAM_DE_NOME = new Set(["EmailInput", "SenhaInput", "input", "select", "textarea", "Input", "Select", "SelectBusca", "Textarea", "InputInteiro", "InputDecimal"]);
const INERTES = new Set(["Spinner", "RedeAviso", "Fragment", "EntradaNumeroExtra"]); // EntradaNumeroExtra: só um <Input>
const SO_DEPOIS_DO_CONTROLE = /^Erro(Opcoes|Apoio|Condicoes|Atividades)$/;

/** Nomes importados de `@phosphor-icons/react` (ícones: SVG, sem botão). */
function icones(fonte) {
  const nomes = new Set();
  for (const m of fonte.matchAll(/import\s+(?:type\s+)?\{([^}]*)\}\s*from\s*["']@phosphor-icons\/react["']/g))
    for (const n of m[1].split(",")) if (n.trim()) nomes.add(n.trim().split(/\s+as\s+/).pop());
  return nomes;
}

/** Só os nomes dos atributos do nível da tag: apaga textos e `{…}`, para `label="como="` não valer como a prop. */
function atributos(abertura) {
  let s = abertura.replace(/"[^"]*"|'[^']*'|`[^`]*`/g, '""');
  for (let antes = ""; antes !== s; ) [antes, s] = [s, s.replace(/\{[^{}]*\}/g, "0")];
  return s;
}

/** `{ linha, tag, motivo }` (linha 1-based) do que reprova em cada `<Field>`: `composto` (falta `como`) ou `sem-nome`. */
export function achar(fonte) {
  const limpo = tira(fonte);
  const inertes = icones(limpo);
  const achados = [];
  const linhaDe = (i) => limpo.slice(0, i).split("\n").length;
  for (const m of limpo.matchAll(/<Field(?=[\s/>])/g)) {
    const fimAbertura = fimDaTag(limpo, m.index + 6);
    if (fimAbertura < 0 || limpo[fimAbertura - 1] === "/") continue;
    const como = /\scomo\s*=/.test(atributos(limpo.slice(m.index, fimAbertura)));
    const fim = limpo.indexOf("</Field>", fimAbertura);
    const ini = m.index + 6; // inclui a própria abertura: um botão dentro de `label={…}` também está no `<label>`
    const trecho = limpo.slice(ini, fim < 0 ? limpo.length : fim);
    let temControle = false;
    let rotulos = 0; // `<label>` abertos: o nome do que está dentro vem deles
    // A tag (não `Array<Tipo>` nem `a < b`) e os fechamentos de `<label>`.
    for (const t of trecho.matchAll(/(?<![\w.)\]])<([A-Za-z][\w.]*)(?=[\s/>])|<\/label>/g)) {
      const tag = t[1];
      const onde = ini + t.index;
      if (!tag) {
        rotulos--;
        continue;
      }
      if (como) {
        const fimTag = fimDaTag(limpo, onde + tag.length + 1);
        const attrs = atributos(limpo.slice(onde, fimTag + 1));
        if (tag === "label" && limpo[fimTag - 1] !== "/") rotulos++;
        else if (PRECISAM_DE_NOME.has(tag) && !rotulos && !/\s(aria-label|aria-labelledby|id)\s*=/.test(attrs))
          achados.push({ linha: linhaDe(onde), tag, motivo: "sem-nome" });
        continue;
      }
      if (CONTROLES.has(tag)) temControle = true;
      else if (tag === "button" || tag === "label" || !((/^[a-z]/.test(tag) || INERTES.has(tag) || inertes.has(tag)) || (temControle && SO_DEPOIS_DO_CONTROLE.test(tag)))) {
        achados.push({ linha: linhaDe(onde), tag, motivo: "composto" });
        break;
      }
    }
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { extensoes: /\.tsx$/, excluir: /\.test\.tsx$/ })) {
    const rel = relative(raiz, arq).replaceAll("\\", "/");
    for (const { linha, tag, motivo } of achar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${linha} <${tag}> ${motivo}`);
  }
  if (erros.length) {
    console.error(
      `check-field-composto: ${erros.length} problema(s) em <Field> (apps/web/src/ui/ui.tsx).\n` +
        "  composto: há botão ou componente composto dentro do <label>; use como=\"div\" ou como=\"grupo\" (componente sem botão entra em INERTES).\n" +
        "  sem-nome: com `como` o título não nomeia o controle; ponha aria-label.\n  " +
        erros.join("\n  "),
    );
    process.exit(1);
  }
  console.log("check-field-composto: ok (nenhum botão dentro de <Field> sem `como`; todo controle com `como` tem nome)");
}
