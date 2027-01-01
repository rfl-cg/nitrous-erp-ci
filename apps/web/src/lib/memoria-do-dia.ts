// O que uma lista do celular lembra (período, busca, filtros) enquanto o app está aberto. Vale só no mesmo dia:
// «Hoje» e «Este mês» mudam de datas na virada. Fica na memória, e não no endereço, para nome não ir ao histórico.
import { hojeISO } from "./datas.ts";

export function memoriaDoDia<T>() {
  const guardados = new Map<string, { dia: string; estado: T }>();
  return {
    lembrar(chave: string): T | undefined {
      const g = guardados.get(chave);
      return g?.dia === hojeISO() ? g.estado : undefined;
    },
    guardar(chave: string, estado: T) {
      guardados.set(chave, { dia: hojeISO(), estado });
    },
  };
}
