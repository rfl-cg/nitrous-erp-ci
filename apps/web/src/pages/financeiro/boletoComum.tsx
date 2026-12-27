import type { Schemas } from "@nitrous/api-client";
import { Warning } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { dataBRd, useFinFormas } from "./comum";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import "./boletos.css";

export type Boleto = Schemas["BoletoResumo"];
export type BoletoDetalhe = Schemas["BoletoDetalhe"];

export const SITUACAO_BOLETO: Record<string, { rotulo: string; cor: string }> = {
  nao_enviado: { rotulo: "Não enviado", cor: "cinza" },
  enviado: { rotulo: "Enviado", cor: "azul" },
  pago: { rotulo: "Pago", cor: "verde" },
  cancelado: { rotulo: "Cancelado", cor: "cinza" },
  protestado: { rotulo: "Protestado", cor: "laranja" },
  rejeitado: { rotulo: "Rejeitado", cor: "vermelho" },
  pendente_confirmacao: { rotulo: "Aguardando o banco", cor: "laranja" },
};

export function SeloBoleto({ situacao, instrucao }: { situacao: string; instrucao?: string }) {
  const s = SITUACAO_BOLETO[situacao] ?? { rotulo: situacao, cor: "cinza" };
  return (
    <span className="cell-name">
      <span className={`status sit-${s.cor}`}>{s.rotulo}</span>
      {instrucao && <small>{instrucao === "baixa" ? "pedido de baixa na próxima remessa" : "protesto na próxima remessa"}</small>}
    </span>
  );
}

export const MOVIMENTO: Record<string, string> = { entrada: "Registrar no banco", baixa: "Pedido de baixa", protesto: "Protesto" };

export const useBoletoBancos = () => useQuery({ queryKey: ["fin-boleto-bancos"], queryFn: () => api.call(api.client.GET("/financeiro/boletos/bancos")), staleTime: 5 * 60_000 });

/**
 * Formas de pagamento que emitem boletos (as únicas que aparecem na remessa e no retorno). `data` é sempre uma lista (vazia sem dado);
 * `consulta` é a consulta de verdade, para o `ErroApoio` (UX-45) saber se a lista nunca carregou.
 */
export function useFormasBoleto() {
  // erro-silencioso: devolve a consulta inteira em `consulta`; cada tela que usa o gancho mostra o erro (ErroCarregar na remessa, ErroApoio no retorno)
  const formas = useFinFormas();
  return { ...formas, consulta: formas, data: (formas.data ?? []).filter((f) => f.emite_boleto && f.ativo) };
}

export function AvisoHomologacao({ texto }: { texto?: string }) {
  if (!texto) return null;
  return (
    <div className="bol-aviso" role="note">
      <Warning className="ic" weight="fill" />
      <span>{texto}</span>
    </div>
  );
}

export function ComoFunciona({ titulo, texto, passos, nota }: { titulo: string; texto: string; passos: [string, string][]; nota: React.ReactNode }) {
  return (
    <aside className="bol-como">
      <h3>{titulo}</h3>
      <p>{texto}</p>
      <ol>
        {passos.map(([t, d]) => (
          <li key={t}>
            <div>
              <b>{t}</b>
              {d}
            </div>
          </li>
        ))}
      </ol>
      <div className="nota">{nota}</div>
    </aside>
  );
}

export function BancosCompativeis() {
  const bancos = useBoletoBancos();
  const prontos = (bancos.data ?? []).filter((b) => b.formatos.length > 0).map((b) => `${b.nome} (${b.formatos.map((f) => (f === "api" ? "API" : f.replace("cnab", "CNAB "))).join(", ")})`);
  const faltam = (bancos.data ?? []).filter((b) => b.formatos.length === 0).map((b) => b.nome);
  // sem isto a falha dizia «—» e «nenhum», como se não houvesse banco (TD-ERRO-LISTAS-d)
  if (!bancos.data && bancos.isError) return <ErroOpcoes q={bancos} oque="os bancos compatíveis" />;
  return (
    <>
      <b>Bancos com layout pronto:</b> {prontos.join("; ") || "—"}. Ainda sem layout: {faltam.join(", ") || "nenhum"}.
    </>
  );
}

// ---------- Código de barras ITF (25): o padrão do boleto, desenhado em SVG ----------
const ITF = ["nnwwn", "wnnnw", "nwnnw", "wwnnn", "nnwnw", "wnwnn", "nwwnn", "nnnww", "wnnwn", "nwnwn"];

/** Barras do código ITF "intercalado 2 de 5": início (4 estreitos), pares de dígitos, fim (largo, estreito, estreito). */
export function barrasITF(codigo: string): { barras: { x: number; w: number }[]; largura: number } {
  const barras: { x: number; w: number }[] = [];
  let x = 0;
  const elemento = (barra: boolean, w: number) => {
    if (barra) barras.push({ x, w });
    x += w;
  };
  [true, false, true, false].forEach((b) => elemento(b, 1));
  for (let i = 0; i + 1 < codigo.length; i += 2) {
    const a = ITF[Number(codigo[i])];
    const b = ITF[Number(codigo[i + 1])];
    for (let k = 0; k < 5; k++) {
      elemento(true, a[k] === "w" ? 3 : 1);
      elemento(false, b[k] === "w" ? 3 : 1);
    }
  }
  elemento(true, 3);
  elemento(false, 1);
  elemento(true, 1);
  return { barras, largura: x };
}

export function CodigoBarras({ codigo }: { codigo: string }) {
  const { barras, largura } = barrasITF(codigo);
  return (
    <svg className="bol-itf" viewBox={`0 0 ${largura} 50`} preserveAspectRatio="none" role="img" aria-label={`Código de barras ${codigo}`} data-testid="codigo-barras" shapeRendering="crispEdges">
      {barras.map((b) => (
        <rect key={b.x} x={b.x} y={0} width={b.w} height={50} fill="#000" />
      ))}
    </svg>
  );
}

function docFmt(d: string) {
  if (d.length === 14) return d.replace(/^(\d{2})(\d{3})(\d{3})(\d{4})(\d{2})$/, "$1.$2.$3/$4-$5");
  if (d.length === 11) return d.replace(/^(\d{3})(\d{3})(\d{3})(\d{2})$/, "$1.$2.$3-$4");
  return d;
}

const ESPECIE: Record<string, string> = { DM: "DM", DS: "DS", NP: "NP", RC: "RC" };

function Via({ d, compensacao }: { d: BoletoDetalhe; compensacao: boolean }) {
  const pag = d.pagador;
  return (
    <section className="bol-via">
      <div className="bol-head">
        <b>{d.banco_nome}</b>
        <span className="cod">
          {d.banco}-{d.banco_dv}
        </span>
        <span className="linha" data-testid="linha-digitavel">
          {d.linha_digitavel}
        </span>
      </div>
      <div className="bol-grid">
        <div className="c9">
          <span>Local de pagamento</span>
          <b>{d.local_pagamento}</b>
        </div>
        <div className="c3 dir">
          <span>Vencimento</span>
          <b>{dataBRd(d.vencimento)}</b>
        </div>
        <div className="c9">
          <span>Beneficiário</span>
          <b>
            {d.cedente.nome} · CNPJ/CPF {docFmt(d.cedente.documento)}
          </b>
        </div>
        <div className="c3 dir">
          <span>Agência / código do beneficiário</span>
          <b>{d.cedente.agencia_conta}</b>
        </div>
        <div className="c2">
          <span>Data do documento</span>
          <b>{dataBRd(d.emissao)}</b>
        </div>
        <div className="c3">
          <span>Nº do documento</span>
          <b>{d.numero_documento}</b>
        </div>
        <div className="c2">
          <span>Espécie doc.</span>
          <b>{ESPECIE[d.especie] ?? d.especie}</b>
        </div>
        <div className="c2">
          <span>Aceite</span>
          <b>{d.aceite ? "A" : "N"}</b>
        </div>
        <div className="c3 dir">
          <span>Nosso número</span>
          <b>{d.nosso_numero}</b>
        </div>
        <div className="c3">
          <span>Carteira</span>
          <b>{d.carteira}</b>
        </div>
        <div className="c3">
          <span>Espécie</span>
          <b>R$</b>
        </div>
        <div className="c3 dir" style={{ gridColumn: "span 6" }}>
          <span>(=) Valor do documento</span>
          <b>{brl(d.valor)}</b>
        </div>
        <div className="c9 tall">
          <span>Instruções (texto de responsabilidade do beneficiário)</span>
          <b>
            {d.instrucoes.map((t) => (
              <span key={t} style={{ display: "block", textTransform: "none", fontSize: 11, color: "#000" }}>
                {t}
              </span>
            ))}
          </b>
        </div>
        <div className="c3 tall dir">
          <span>(=) Valor cobrado</span>
          <b>&nbsp;</b>
        </div>
        <div className="c12">
          <span>Pagador</span>
          <b>
            {pag.nome} · CPF/CNPJ {docFmt(pag.documento)}
            {pag.endereco ? ` · ${pag.endereco}` : ""}
            {pag.cidade ? ` · ${pag.cidade}/${pag.uf}` : ""}
            {pag.cep ? ` · CEP ${pag.cep.replace(/^(\d{5})(\d{3})$/, "$1-$2")}` : ""}
          </b>
        </div>
      </div>
      {compensacao && (
        <div className="bol-barras">
          <CodigoBarras codigo={d.codigo_barras} />
        </div>
      )}
    </section>
  );
}

/** O boleto como sai impresso: recibo do pagador e ficha de compensação com código de barras. */
export function BoletoDocumento({ d }: { d: BoletoDetalhe }) {
  return (
    <div className="bol-doc" data-testid="boleto-documento">
      <Via d={d} compensacao={false} />
      <div className="bol-corte">Corte aqui</div>
      <Via d={d} compensacao />
    </div>
  );
}
