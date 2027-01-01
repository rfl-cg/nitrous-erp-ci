import { imprimirDocumento } from "../../lib/documentos";
import type { Schemas } from "@nitrous/api-client";
import { useEffect } from "react";
import { createPortal } from "react-dom";
import { barcodeSVG } from "../../lib/barcode";
import { fmtDiaISO } from "../../lib/datas";
import { brl } from "../../lib/format";

type Config = Schemas["ConfigEtiqueta"];

export const PAGINAS = { a4: [210, 297], carta: [215.9, 279.4] } as const;
export const FONTES: Record<string, string> = { helvetica: "Helvetica, Arial, sans-serif", courier: "'Courier New', monospace", times: "'Times New Roman', serif" };

/** Dados de uma etiqueta. lote/validade/valor_de/promocional só vêm da impressão a partir de Estoque › Lotes (ETQ-01). */
export type Dados = { nome: string; codigo: string; codigo_barras: string; valor: string; lote?: string; validade?: string; valor_de?: string; promocional?: boolean; localizacao?: string };

/** Uma etiqueta desenhada em mm (escala = px por mm). */
export function Etiqueta({ cfg, dados, escala, sel, onPointerDown }: { cfg: Config; dados: Dados; escala?: number; sel?: number; onPointerDown?: (i: number, e: React.PointerEvent<HTMLElement>) => void }) {
  const u = (mm: number) => (escala ? `${mm * escala}px` : `${mm}mm`);
  const pt = (n: number) => (escala ? `${n * 0.3528 * escala}px` : `${n}pt`);
  const nome = cfg.limite_caracteres ? dados.nome.slice(0, cfg.limite_caracteres) : dados.nome;
  return (
    <>
      {cfg.campos.map((k, i) => {
        const conteudo =
          k.campo === "codigo_barras" ? (
            dados.codigo_barras || dados.codigo ? (
              <div style={{ width: "100%", height: "100%" }} dangerouslySetInnerHTML={{ __html: barcodeSVG(dados.codigo_barras || dados.codigo) }} />
            ) : null
          ) : (
            {
              nome,
              codigo: dados.codigo,
              localizacao: dados.localizacao ?? "",
              valor: brl(dados.valor),
              descricao: cfg.descricao_topo ?? "",
              texto: k.texto ?? "",
              lote: dados.lote ? `Lote ${dados.lote}` : "",
              validade: dados.validade ? `Val. ${fmtDiaISO(dados.validade, "")}` : "",
              preco_promocional: dados.promocional ? brl(dados.valor) : "",
              preco_de: dados.valor_de ? <s>{brl(dados.valor_de)}</s> : "",
            }[k.campo]
          );
        return (
          <div
            key={i}
            className={`eti-campo ${sel === i ? "on" : ""}`}
            onPointerDown={onPointerDown ? (e) => onPointerDown(i, e) : undefined}
            style={{
              position: "absolute",
              left: u(k.x),
              top: u(k.y),
              width: u(k.largura),
              height: u(k.altura),
              fontFamily: FONTES[cfg.fonte],
              fontSize: pt(k.fonte_pt || cfg.fonte_pt),
              fontWeight: k.negrito ? 700 : 400,
              fontStyle: k.italico ? "italic" : undefined,
              textDecoration: k.sublinhado ? "underline" : undefined,
              textAlign: k.alinhamento === "centro" ? "center" : k.alinhamento === "direita" ? "right" : "left",
              overflow: "hidden",
              lineHeight: 1.1,
              color: "#000",
            }}
          >
            {conteudo}
          </div>
        );
      })}
    </>
  );
}


/** Monta as folhas fora da tela e abre a impressão do navegador. */
export function Impressao({ cfg, itens, onFim }: { cfg: Config; itens: Dados[]; onFim: () => void }) {
  const porPagina = cfg.colunas * cfg.linhas;
  const [W, H] = cfg.pagina === "bobina" ? [cfg.margem_lateral_mm * 2 + cfg.passo_horizontal_mm * (cfg.colunas - 1) + cfg.largura_mm, cfg.margem_superior_mm + cfg.passo_vertical_mm * (cfg.linhas - 1) + cfg.altura_mm] : PAGINAS[cfg.pagina];
  const paginas: Dados[][] = [];
  for (let i = 0; i < itens.length; i += porPagina) paginas.push(itens.slice(i, i + porPagina));
  useEffect(() => {
    const st = document.createElement("style");
    st.textContent = `@page { size: ${W}mm ${H}mm; margin: 0 }`;
    document.head.appendChild(st);
    const fim = () => onFim();
    window.addEventListener("afterprint", fim);
    const t = setTimeout(() => imprimirDocumento(undefined, fim), 300);
    return () => {
      clearTimeout(t);
      window.removeEventListener("afterprint", fim);
      st.remove();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- imprime uma vez, na montagem
  }, []);
  return createPortal(
    <div className="print-area" aria-hidden="true" style={{ position: "fixed", left: -10000, top: 0 }}>
      {paginas.map((p, pi) => (
        <div key={pi} className="print-page" style={{ width: `${W}mm`, height: `${H}mm`, overflow: "hidden" }}>
          {p.map((d, i) => (
            <div
              key={i}
              style={{
                position: "absolute",
                left: `${cfg.margem_lateral_mm + (i % cfg.colunas) * Math.max(cfg.passo_horizontal_mm, cfg.largura_mm)}mm`,
                top: `${cfg.margem_superior_mm + Math.floor(i / cfg.colunas) * Math.max(cfg.passo_vertical_mm, cfg.altura_mm)}mm`,
                width: `${cfg.largura_mm}mm`,
                height: `${cfg.altura_mm}mm`,
              }}
            >
              <Etiqueta cfg={cfg} dados={d} />
            </div>
          ))}
        </div>
      ))}
    </div>,
    document.body,
  );
}
