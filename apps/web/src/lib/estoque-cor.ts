// A regra de cor do estoque, uma só: a lista do computador usa a classe; as telas do celular usam o tom e o texto.
import { comUnidade, parseNum, qtd } from "./numeros.ts";

/** Classe de cor do estoque na lista. */
export function classeEstoque(atual: string, minimo: string) {
  const a = parseNum(atual);
  const m = parseNum(minimo);
  if (a < 0) return "estq neg";
  if (a === 0) return "estq neg";
  if (m > 0 && a < m) return "estq low";
  return "estq";
}

/** O mesmo critério para o celular: tom de cor, texto («Esgotado» no zero) e o aviso de estoque baixo. */
export function estoqueExibido(atual: string, minimo: string, unidade?: string) {
  const classe = classeEstoque(atual, minimo);
  const baixo = classe === "estq low";
  const tom: "perigo" | "aviso" | undefined = classe === "estq neg" ? "perigo" : baixo ? "aviso" : undefined;
  // quantidade-br:ok exibição somente leitura de saldo de estoque
  const texto = parseNum(atual) === 0 ? "Esgotado" : comUnidade(qtd(atual), unidade);
  return { tom, baixo, texto };
}
