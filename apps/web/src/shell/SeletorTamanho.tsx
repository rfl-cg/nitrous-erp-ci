import type { SelectHTMLAttributes } from "react";
import { AUTOMATICO, ESCOLHAS, rotuloDoTamanho, type Escolha } from "../lib/tamanho-tela";
import type { TamanhoTela } from "./tamanho-pref";

/** O seletor do «Tamanho da tela», igual no menu da conta e na gaveta. Com um valor escolhido que não cabe, mostra o que vale aqui. */
export function SeletorTamanho({ tam, ...attrs }: { tam: Pick<TamanhoTela, "escolha" | "efetivo" | "automatico" | "definir" | "cabe"> } & SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select {...attrs} className="tamanho-sel" value={tam.escolha === AUTOMATICO ? AUTOMATICO : tam.efetivo} onChange={(e) => tam.definir(Number(e.target.value) as Escolha)}>
      {ESCOLHAS.map((t) => <option key={t} value={t} disabled={!tam.cabe(t)}>{rotuloDoTamanho(t, tam.automatico)}</option>)}
    </select>
  );
}
