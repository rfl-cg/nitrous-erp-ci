import { Link } from "@tanstack/react-router";
import type { MouseEvent, ReactNode } from "react";
import { destino } from "../lib/destino";
import { ehNovaAba } from "./linhaClicavel";

/**
 * Link de verdade na célula principal de uma linha clicável (A11Y-04): o leitor de tela anuncia o destino, dá para
 * «abrir em nova aba» e copiar o endereço. Parece texto comum (herda a cor, sem sublinhado; `.lk-linha` em styles.css).
 * Uso: `<tr {...linhaClicavel(abrir, { href })}> … <LinkLinha href={href}>{nome}</LinkLinha>`.
 * `aoAbrir`: quando o clique simples deve fazer o mesmo que a linha (ex.: abrir o painel lateral em vez de navegar);
 * Ctrl, Cmd e botão do meio seguem para o navegador abrir o endereço em nova aba.
 */
export function LinkLinha({ href, aoAbrir, children }: { href: string; aoAbrir?: () => void; children: ReactNode }) {
  return (
    <Link
      {...destino(href)}
      className="lk-linha"
      onClick={aoAbrir ? (e: MouseEvent<HTMLAnchorElement>) => {
        if (ehNovaAba(e) || e.shiftKey || e.altKey) return;
        e.preventDefault();
        aoAbrir();
      } : undefined}
    >
      {children}
    </Link>
  );
}

/**
 * Botão na célula principal de uma linha que abre uma GAVETA ou modal por estado local, sem rota (A11Y-07): o leitor de tela
 * anuncia a ação (`aria-haspopup="dialog"`) e Tab chega nele. Parece texto comum (`.linha-abrir` em styles.css).
 * Uso: `<tr {...linhaClicavel(abrir)}> … <CelulaAbrir aoAbrir={abrir}>{numero}</CelulaAbrir>`. O clique no botão não passa pela
 * linha (`button` está em IGNORA_NA_LINHA), então abre uma vez só; o foco volta a ele quando a camada fecha (`useLayer`).
 */
export function CelulaAbrir({ aoAbrir, children }: { aoAbrir: () => void; children: ReactNode }) {
  return (
    <button type="button" className="linha-abrir" aria-haspopup="dialog" onClick={aoAbrir}>
      {children}
    </button>
  );
}
