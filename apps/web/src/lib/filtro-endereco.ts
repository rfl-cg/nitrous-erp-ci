// Filtros que chegam no endereço de uma lista: é assim que o Início do celular abre cada lista já filtrada
// (CEL-03). Sem o filtro no endereço, a lista abre como sempre abriu.
import { fmtDiaISO, hojeISO, type Periodo } from "./datas.ts";

const DIA = /^\d{4}-\d{2}-\d{2}$/;

export function doEndereco(nome: string, busca: string = location.search): string {
  const v = new URLSearchParams(busca).get(nome) ?? "";
  // o roteador grava entre aspas o texto com forma de JSON («true», «123»): sem tirá-las, a lista mandaria «"true"» à API
  return v.length > 1 && v.startsWith('"') && v.endsWith('"') ? v.slice(1, -1) : v;
}

/** `?de=AAAA-MM-DD&ate=AAAA-MM-DD`: o período pedido no endereço; `null` quando não há (ou veio errado). */
export function periodoDoEndereco(busca: string = location.search, hoje: string = hojeISO()): Periodo | null {
  const de = doEndereco("de", busca);
  const ate = doEndereco("ate", busca);
  if (!DIA.test(de) || !DIA.test(ate) || de > ate) return null;
  if (de === ate) return { de, ate, rotulo: de === hoje ? "Hoje" : fmtDiaISO(de) };
  return { de, ate, rotulo: `${fmtDiaISO(de)} a ${fmtDiaISO(ate)}` };
}
