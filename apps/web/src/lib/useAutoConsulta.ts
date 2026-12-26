import { useEffect, useReducer, useRef, useState } from "react";
import { criarAutoConsulta, type AutoConsulta, type OpcoesAutoConsulta } from "./auto-consulta.ts";

/**
 * Gancho do campo que se preenche sozinho (CNPJ-62). Sem import da API: o console também usa. As funções passadas valem as do desenho mais
 * recente, então `aoAchar` pode ler o estado da tela. Para o CNPJ use `useCnpjAuto`; para o CEP, `useCepAuto`.
 */
export function useAutoConsulta<T>(opcoes: Omit<OpcoesAutoConsulta<T>, "aoMudar" | "conhecido"> & { conhecido?: string }): AutoConsulta<T> {
  const [, redesenhar] = useReducer((n: number) => n + 1, 0);
  const o = useRef(opcoes);
  o.current = opcoes;
  const digitados = useRef<{ texto: string; campo: string }[]>([]);
  const [controle] = useState(() => {
    const c = criarAutoConsulta<T>({
      completo: (t) => o.current.completo(t),
      buscar: (chave) => o.current.buscar(chave),
      aoAchar: (dados, chave, campo) => o.current.aoAchar?.(dados, chave, campo),
      aoFalhar: (erro, chave, campo) => o.current.aoFalhar?.(erro, chave, campo),
      saiu: (de, texto) => !!o.current.saiu?.(de, texto),
      aoSair: (campo, de) => o.current.aoSair?.(campo, de),
      conhecido: () => o.current.conhecido,
      aoMudar: redesenhar,
    });
    // o que se digita é consultado depois do desenho: assim `aoAchar` (até o da resposta guardada) já enxerga o que acabou de ser escrito
    const gancho: AutoConsulta<T> = {
      ...c,
      digitou(texto, campo = "") {
        digitados.current.push({ texto, campo });
        redesenhar();
      },
      esquecer(campo = "") {
        digitados.current = digitados.current.filter((d) => d.campo !== campo);
        c.esquecer(campo);
      },
    };
    return { c, gancho };
  });
  useEffect(() => {
    for (const d of digitados.current.splice(0)) controle.c.digitou(d.texto, d.campo);
  });
  return controle.gancho;
}
