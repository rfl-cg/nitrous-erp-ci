// As regras do Início do celular (CEL-03), sem tela: o que entra no pedido ao Painel e como os números viram texto.
// Testado em apps/web/tests/inicio-celular.test.mjs.
import { somaDias } from "../../lib/datas.ts";

/** A semana do cartão de vendas: os 7 dias até hoje e, um antes, o mesmo dia da semana anterior (8 pontos). */
export const semanaDoInicio = (hoje: string) => ({ de: somaDias(hoje, -7), ate: hoje });

const CURTOS = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];
const LONGOS = ["domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"];
const diaDaSemana = (iso: string) => {
  const [a, m, d] = iso.split("-").map(Number);
  return new Date(a!, m! - 1, d).getDay();
};
/** O mesmo dia da semana anterior, com o artigo certo: «do sábado anterior», «na segunda-feira anterior». */
const diaAnterior = (hoje: string, preposicao: "d" | "n") => {
  const n = diaDaSemana(hoje);
  return `${preposicao}${n === 0 || n === 6 ? "o" : "a"} ${LONGOS[n]} anterior`;
};

export type DiaDeVendas = { dia: string; rotulo: string; valor: number; hoje: boolean };
export type VendasDoDia = { total: number; anterior: number; dias: DiaDeVendas[] };

/** `valores` vem do widget «Vendas ao longo do tempo» por dia, de `semanaDoInicio`: o primeiro é o da semana anterior. */
export function vendasDoDia(valores: number[], hoje: string): VendasDoDia {
  const oito = Array.from({ length: 8 }, (_, i) => valores[i] ?? 0);
  return {
    total: oito[7]!,
    anterior: oito[0]!,
    dias: oito.slice(1).map((valor, i) => {
      const dia = somaDias(hoje, i - 6);
      return { dia, rotulo: CURTOS[diaDaSemana(dia)]!, valor, hoje: i === 6 };
    }),
  };
}

export type Comparacao = { texto: string; tom: "sucesso" | "perigo" | "neutro" };

/** A frase sob o total: sem venda no dia de comparação não há porcentagem a dizer. */
export function comparacaoDoDia(total: number, anterior: number, hoje: string): Comparacao {
  if (anterior <= 0) return { texto: `Sem vendas ${diaAnterior(hoje, "n")}`, tom: "neutro" };
  const quando = diaAnterior(hoje, "d");
  const pct = Math.round(((total - anterior) / anterior) * 100);
  if (pct === 0) return { texto: `Mesmo valor ${quando}`, tom: "neutro" };
  return { texto: `${Math.abs(pct)} % ${pct > 0 ? "acima" : "abaixo"} ${quando}`, tom: pct > 0 ? "sucesso" : "perigo" };
}

/** Altura de cada barra, de 0 a 100; um dia com venda nunca some (mínimo de 4). */
export function alturas(dias: { valor: number }[]): number[] {
  const maior = Math.max(0, ...dias.map((d) => d.valor));
  return dias.map((d) => (maior <= 0 || d.valor <= 0 ? 0 : Math.max(4, Math.round((d.valor / maior) * 100))));
}

/** «1 conta», «6 contas». */
export const contagemDe = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`;

/** Os nomes dos produtos da linha de estoque: os primeiros e quantos ficaram de fora. */
export function resumoDeNomes(nomes: string[], total: number, mostrar = 2): string {
  const primeiros = nomes.slice(0, mostrar);
  const resto = total - primeiros.length;
  return resto > 0 ? `${primeiros.join(", ")} e mais ${resto}` : primeiros.join(", ");
}
