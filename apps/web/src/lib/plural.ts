// Singular e plural (DUP-68, UX-69, UX-72). Módulo folha, sem imports: lib/format.ts reexporta (é de lá que as telas
// importam) e lib/datas.ts usa daqui, para os dois não se importarem em ciclo.

/** Singular ou plural pelo número: `plural(n, "produto", "produtos")`. Devolve só a palavra; o número o chamador escreve (`inteiro(n)` quando for grande). Só 1 é singular (0 e os demais vão no plural, como em «0 itens»). */
export const plural = (n: number, um: string, varios: string) => (n === 1 ? um : varios);

/** O número e a palavra concordando: `contagem(1, "baixado", "baixados")` → «1 baixado»; `contagem(0, …)` → «0 baixados». */
export const contagem = (n: number, um: string, varios: string) => `${n} ${plural(n, um, varios)}`;

/** «Nenhum»/«Nenhuma» concordando com o nome (UX-76): o artigo é o do nome, como em `ETAPA` e `PAPEIS` («a venda», «o boleto»). */
export const nenhum = (artigo: "o" | "a", oque: string) => `${artigo === "a" ? "Nenhuma" : "Nenhum"} ${oque}`;
