import type { Comparacao } from "./tipos";
import { dataLocal, diaISO, hojeISO, intervaloDoMes, ultimosDias } from "../lib/datas.ts";

export const PERIODOS: { id: string; rotulo: string }[] = [
  { id: "hoje", rotulo: "Hoje" },
  { id: "7d", rotulo: "7 dias" },
  { id: "30d", rotulo: "30 dias" },
  { id: "mes", rotulo: "Este mês" },
  { id: "ano", rotulo: "Este ano" },
  { id: "custom", rotulo: "Personalizado" },
];

export const COMPARACOES: { id: Comparacao; rotulo: string }[] = [
  { id: "anterior", rotulo: "Período anterior" },
  { id: "ano_passado", rotulo: "Mesmo período do ano passado" },
  { id: "nenhum", rotulo: "Não comparar" },
];

export const iso = dataLocal;
export const parseIso = (s: string) => {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
};
export const somaDias = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);

/** «Hoje» no fuso da empresa (Brasília), independente do fuso do computador. */
export const hojeEmpresa = () => parseIso(diaISO());

/** Datas do atalho de período; o servidor recebe datas, não «7d». `hoje` (AAAA-MM-DD, Brasília) existe para o teste fixar o dia. */
export function faixa(id: string, custom?: { de: string; ate: string }, hoje: string = hojeISO()): { de: string; ate: string } {
  if (id === "custom" && custom) return custom.de <= custom.ate ? custom : { de: custom.ate, ate: custom.de };
  if (id === "7d") return ultimosDias(7, hoje);
  if (id === "30d") return ultimosDias(30, hoje);
  if (id === "mes") return { de: intervaloDoMes(0, hoje).de, ate: hoje };
  if (id === "ano") return { de: `${hoje.slice(0, 4)}-01-01`, ate: hoje };
  return { de: hoje, ate: hoje };
}

export const rotuloPeriodo = (id: string) => PERIODOS.find((p) => p.id === id)?.rotulo ?? id;
