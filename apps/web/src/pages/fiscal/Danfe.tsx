import { agendarImpressao, imprimirDocumento } from "../../lib/documentos";
import type { Schemas } from "@nitrous/api-client";
import { DownloadSimple, Printer } from "@phosphor-icons/react";
import { useQueries, useQuery } from "@tanstack/react-query";
import qrcode from "qrcode-generator";
import { useEffect } from "react";
import { barcodeSVG } from "../../lib/barcode";
import { brl, dataHoraBR, formatDoc, plural } from "../../lib/format";
import { fmtDiaISO } from "../../lib/datas";
import { chamarPublico, clientePublico, linkSemDocumento } from "../../lib/publico";
import { api } from "../../lib/session";
import { Spinner } from "../../ui/ui";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { CartaoLinkPublico } from "../../ui/CartaoLinkPublico";
import "../vendas/vendas.css";
import "../vendas/cupom.css";
import "./fiscal.css";
import { FORMATOS_PADRAO, useFormatosGerais, type FormatosGerais } from "../../lib/gerais";
import { numeroCasas, virgula } from "../../lib/numeros";

export type DanfeDados = Schemas["Danfe"];

const num = (s?: string | null) => Number(s ?? 0) || 0;
const fmt = (s?: string | null, casas = 2) => numeroCasas(num(s), casas);
const endereco = (p: Schemas["DanfeParte"]) => [p.endereco, p.bairro, [p.municipio, p.uf].filter(Boolean).join("/"), p.cep && `CEP ${p.cep}`].filter(Boolean).join(" · ");

function qrDataURL(texto: string) {
  const q = qrcode(0, "M");
  q.addData(texto);
  q.make();
  return q.createDataURL(4, 1);
}
const barrasDataURL = (chave: string) => `data:image/svg+xml;utf8,${encodeURIComponent(barcodeSVG(chave, false, /^\d{44}$/.test(chave) ? "C" : "B"))}`;

/** Faixa de alerta: rascunho, simulação, homologação, cancelada, denegada. */
function Faixa({ d }: { d: DanfeDados }) {
  if (!d.aviso) return null;
  return (
    <div className="danfe-faixa" role="status" data-testid="danfe-aviso">
      {d.aviso}
    </div>
  );
}

/** GAR-01: informação da loja, separada do documento (não está no XML, então não faz parte do DANFE). */
function Garantia({ d }: { d: DanfeDados }) {
  if (!d.garantia?.length) return null;
  return (
    <section className="danfe-garantia" data-testid="danfe-garantia">
      <h2>Garantia da loja (não faz parte do DANFE)</h2>
      {d.garantia.map((g, i) => (
        <div key={i}>{g.descricao}: válida até {fmtDiaISO(g.ate)}</div>
      ))}
    </section>
  );
}

function camposRTC(r: Schemas["DanfeRTCTotais"]): [string, string][] {
  // Nota do Simples (gTribSN): as posições do IBS e da CBS mostram os valores do Simples. No excesso de sublimite há o IBS do regime
  // regular (gIBS), que continua nas posições dele.
  const simples = !!(r.ibs_sn || r.cbs_sn);
  const campos: [string, string][] = [
    simples ? ["Valor da CBS do Simples", r.cbs_sn ?? ""] : ["Valor da CBS", r.cbs],
    simples && !r.ibs_uf ? ["Valor do IBS do Simples", r.ibs_sn ?? ""] : ["Valor do IBS UF", r.ibs_uf],
    ["Valor do IBS Município", r.ibs_mun], ["Valor do Imposto Seletivo", r.is],
  ];
  if (r.ibs_mono || r.cbs_mono || r.ibs_mono_reten || r.cbs_mono_reten) {
    campos.push(
      ["Valor do IBS Monofásico", r.ibs_mono], ["Valor da CBS Monofásica", r.cbs_mono],
      ["Valor do IBS Monofásico por Retenção", r.ibs_mono_reten], ["Valor da CBS Monofásica por Retenção", r.cbs_mono_reten],
    );
  }
  return campos;
}

function QuadroDanfe({ campos }: { campos: [string, string][] }) {
  return <dl className="danfe-rtc-quadro">{campos.map(([rotulo, valor]) => (
    <div key={rotulo}><dt>{rotulo}</dt><dd>{valor}</dd></div>
  ))}</dl>;
}

function TotaisRTC({ d, r }: { d: DanfeDados; r: Schemas["DanfeRTCTotais"] }) {
  const t = d.totais;
  const totais = camposRTC(r).map(([rotulo, valor]): [string, string] => [rotulo, valor ? brl(valor) : ""]);
  return <>
    <h2>Total dos produtos e total da nota</h2>
    <QuadroDanfe campos={[
      ["Valor dos produtos", brl(t.produtos)], ["Valor do frete", brl(t.frete)],
      ["Valor do seguro", brl(t.seguro)], ["Desconto", brl(t.desconto)],
      ["Outras despesas", brl(t.outras)],
    ]} />
    <QuadroDanfe campos={[["Valor total da nota", brl(t.total)]]} />
    <h2>Total do ICMS/IPI</h2>
    <QuadroDanfe campos={[
      ["Base de cálculo do ICMS", brl(t.base_icms)], ["Valor do ICMS", brl(t.icms)],
      ["Base de cálculo do ICMS ST", brl(t.base_st)], ["Valor do ICMS ST", brl(t.st)], ["Valor do IPI", brl(t.ipi)],
    ]} />
    {r.icms_adicional?.map((linha) => (
      <QuadroDanfe key={linha[0].rotulo} campos={linha.map(({ rotulo, valor }) => [rotulo, virgula(valor)])} />
    ))}
    <h2>Total do IBS/CBS/IS</h2>
    <QuadroDanfe campos={totais.slice(0, 4)} />
    {totais.length > 4 && <QuadroDanfe campos={totais.slice(4)} />}
    {r.issqn && <>
      <h2>Cálculo do ISSQN</h2>
      <QuadroDanfe campos={r.issqn.map(({ rotulo, valor }) => [rotulo, virgula(valor)])} />
    </>}
  </>;
}


function TributosItem({ rotulo, campos, sufixo = "" }: { rotulo: string; campos: [string, string | undefined][]; sufixo?: string }) {
  return <td className="r" data-rotulo={rotulo}>{campos.map(([rotulo, valor]) => valor && (
    <div key={rotulo}>{rotulo} {virgula(valor)}{sufixo}</div>
  ))}</td>;
}

function ProdutosRTC({ itens, formatos = FORMATOS_PADRAO }: { itens: DanfeDados["itens"]; formatos?: FormatosGerais }) {
  return <table aria-label="Dados dos produtos / serviços" className="danfe-rtc-itens">
    <thead><tr>
      <th>Descrição do produto / serviço</th><th>CST / CFOP</th><th>Qtd. / Un.</th>
      <th className="r">Valor unit.</th><th className="r">Valor total</th>
      <th className="r">Bases de cálculo</th><th className="r">Alíquotas</th><th className="r">Valor dos tributos</th>
    </tr></thead>
    <tbody>{itens.map((it) => {
      const r = it.rtc;
      return <tr key={it.ordem}>
        <td>{it.descricao}<div>{it.codigo} · NCM {it.ncm}</div>{r?.classificacao && <div>cClassTrib {r.classificacao}</div>}</td>
        <td data-rotulo="CST / CFOP">{it.cst}<div>{it.cfop}</div></td>
        <td data-rotulo="Qtd. / Un.">{formatos.qtd(it.quantidade)}<div>{it.unidade}</div></td>
        <td className="r" data-rotulo="Valor unit.">{formatos.valorUnit(it.valor_unit)}</td>
        <td className="r" data-rotulo="Valor total">{fmt(it.valor_total)}</td>
        <TributosItem rotulo="Bases de cálculo" campos={[["ICMS", it.base_icms], ["IBS/CBS", r?.base], ["IS", r?.base_is], ["IPI", r?.base_ipi]]} />
        <TributosItem rotulo="Alíquotas" sufixo="%" campos={[
          ["ICMS", it.aliquota_icms], ["IPI", it.aliquota_ipi], ["IBS UF", r?.aliq_ibs_uf],
          ["IBS MUN", r?.aliq_ibs_mun], ["CBS", r?.aliq_cbs], ["IS", r?.aliq_is],
          ["IBS SN", r?.aliq_ibs_sn], ["CBS SN", r?.aliq_cbs_sn],
        ]} />
        <TributosItem rotulo="Valor dos tributos" campos={[
          ["ICMS", it.valor_icms], ["IPI", it.valor_ipi], ["IBS UF", r?.ibs_uf],
          ["IBS MUN", r?.ibs_mun], ["CBS", r?.cbs], ["IS", r?.is],
          ["IBS SN", r?.ibs_sn], ["CBS SN", r?.cbs_sn],
        ]} />
      </tr>;
    })}</tbody>
  </table>;
}

/** DANFE da NF-e em A4 (retrato), gerado pelo Nitrous a partir dos dados autorizados. */
export function DanfeA4({ d, formatos = FORMATOS_PADRAO }: { d: DanfeDados; formatos?: FormatosGerais }) {
  const dest = d.destinatario;
  const emitente = d.emitente;
  const pagamentos = d.pagamentos.length > 0 && (
    <>
      <h2>Pagamento</h2>
      <table aria-label="Pagamento">
        <tbody>
          {d.pagamentos.map((p, i) => (
            <tr key={i}>
              <td>{p.forma}</td>
              <td className="r">{brl(p.valor)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
  return (
    <article className={d.rtc ? "doc danfe danfe-rtc" : "doc danfe"} data-testid="danfe-a4">
      <Faixa d={d} />
      <div className="cab">
 {d.logo && <img src={d.logo} alt="Logomarca da empresa" style={{maxWidth:160,maxHeight:70,objectFit:"contain"}} />}
        <div>
          <h1>{emitente.fantasia || emitente.nome}</h1>
          <small>{emitente.nome}</small>
          <small>{endereco(emitente)}</small>
          <small>
            CNPJ {formatDoc(emitente.documento)} · IE {emitente.ie || "—"}
          </small>
        </div>
        <div style={{ textAlign: "right" }}>
          <h1>DANFE</h1>
          <small>Documento Auxiliar da Nota Fiscal Eletrônica</small>
          <small>{d.tipo_operacao === 1 ? "1 - Saída" : "0 - Entrada"}</small>
          <small>
            Nº {d.numero} · Série {d.serie}
          </small>
        </div>
      </div>
      {d.chave && (
        <div className="danfe-chave">
          <img src={barrasDataURL(d.chave)} alt="Código de barras da chave de acesso" height={38} style={{ width: "100%", maxWidth: 520 }} />
          <small>Chave de acesso</small>
          <b className="mono" data-testid="danfe-chave">
            {d.chave_formatada}
          </b>
          <small>
            Protocolo de autorização: <span className="mono">{d.protocolo || "—"}</span>
            {d.autorizada_em && <> · {dataHoraBR(d.autorizada_em)}</>}
          </small>
        </div>
      )}
      <h2>Natureza da operação</h2>
      <div>{d.natureza || "—"}</div>
      {d.rtc && <QuadroDanfe campos={[
        ["Código do Regime Tributário", d.rtc.crt],
        ["Tipo de Regime de Apuração do IBS e da CBS", ""],
      ]} />}
      <h2>Destinatário</h2>
      {dest ? (
        <div>
          <b>{dest.nome}</b> · {formatDoc(dest.documento)}
          {dest.ie && <> · IE {dest.ie}</>}
          <div>{endereco(dest)}</div>
        </div>
      ) : (
        <div>Consumidor não identificado</div>
      )}
      <div style={{ marginTop: 4 }}>
        Emissão: {dataHoraBR(d.emissao)}
        {d.data_saida && <> · Saída: {dataHoraBR(d.data_saida)}</>}
      </div>
      {d.rtc && pagamentos}
      {d.rtc ? <TotaisRTC d={d} r={d.rtc} /> : <>
        <h2>Produtos</h2>
        <table aria-label="Produtos">
          <thead>
            <tr>
              <th>Código</th>
              <th>Descrição</th>
              <th>NCM</th>
              <th>CST</th>
              <th>CFOP</th>
              <th>Un.</th>
              <th className="r">Qtd.</th>
              <th className="r">Valor unit.</th>
              <th className="r">Total</th>
              <th className="r">BC ICMS</th>
              <th className="r">ICMS</th>
              <th className="r">Alíq.</th>
            </tr>
          </thead>
          <tbody>
            {d.itens.map((it) => (
              <tr key={it.ordem}>
                <td>{it.codigo}</td>
                <td>{it.descricao}</td>
                <td>{it.ncm}</td>
                <td>{it.cst}</td>
                <td>{it.cfop}</td>
                <td>{it.unidade}</td>
                <td className="r">{formatos.qtd(it.quantidade)}</td>
                <td className="r">{formatos.valorUnit(it.valor_unit)}</td>
                <td className="r">{fmt(it.valor_total)}</td>
                <td className="r">{fmt(it.base_icms)}</td>
                <td className="r">{fmt(it.valor_icms)}</td>
                <td className="r">{fmt(it.aliquota_icms)}%</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="tot">
          <div>
            <span>Produtos</span>
            <span>{brl(d.totais.produtos)}</span>
          </div>
          {num(d.totais.frete) > 0 && (
            <div>
              <span>Frete</span>
              <span>{brl(d.totais.frete)}</span>
            </div>
          )}
          {num(d.totais.desconto) > 0 && (
            <div>
              <span>Desconto</span>
              <span>− {brl(d.totais.desconto)}</span>
            </div>
          )}
          <div>
            <span>Base do ICMS</span>
            <span>{brl(d.totais.base_icms)}</span>
          </div>
          <div>
            <span>ICMS</span>
            <span>{brl(d.totais.icms)}</span>
          </div>
          {num(d.totais.st) > 0 && (
            <div>
              <span>ICMS ST</span>
              <span>{brl(d.totais.st)}</span>
            </div>
          )}
          {num(d.totais.ipi) > 0 && (
            <div>
              <span>IPI</span>
              <span>{brl(d.totais.ipi)}</span>
            </div>
          )}
          {d.totais.ibscbs && (
            <>
              <div>
                <span>IBS (UF + município)</span>
                <span>{brl(d.totais.ibscbs.ibs)}</span>
              </div>
              <div>
                <span>CBS</span>
                <span>{brl(d.totais.ibscbs.cbs)}</span>
              </div>
            </>
          )}
          <div className="g">
            <span>Total da nota</span>
            <span>{brl(d.totais.total)}</span>
          </div>
        </div>
      </>}
      <h2>Transporte</h2>
      <div>
        {d.transporte.modalidade}
        {d.transporte.nome && <> · {d.transporte.nome}</>}
        {d.transporte.quantidade && <> · {d.transporte.quantidade} {plural(Number(d.transporte.quantidade), "volume", "volumes")}</>}
        {d.transporte.marca && <> · Marca {d.transporte.marca}</>}
        {d.transporte.numeracao && <> · Numeração {d.transporte.numeracao}</>}
        {d.transporte.veiculo && <> · Veículo {d.transporte.veiculo}</>}
        {d.transporte.reboques && <> · Reboques {d.transporte.reboques}</>}
      </div>
      {!d.rtc && pagamentos}
      {d.rtc && <>
        <h2>Dados dos produtos / serviços</h2>
        <ProdutosRTC itens={d.itens} formatos={formatos} />
      </>}
      {(d.info_complementar || d.info_fisco) && (
        <>
          <h2>Informações complementares</h2>
          <p className="obs">{[d.info_complementar, d.info_fisco].filter(Boolean).join("\n")}</p>
        </>
      )}
      {d.cartas.length > 0 && (
        <>
          <h2>Cartas de correção</h2>
          {d.cartas.map((c) => (
            <div key={c.id}>
              {c.sequencia}. {c.texto} <small>({dataHoraBR(c.criado_em)})</small>
            </div>
          ))}
        </>
      )}
      <Garantia d={d} />
    </article>
  );
}

/** DANFE NFC-e em bobina de 80 mm: itens, total, forma de pagamento, chave, protocolo e QR Code do XML autorizado. */
export function DanfeCupom({ d, formatos = FORMATOS_PADRAO }: { d: DanfeDados; formatos?: FormatosGerais }) {
  // Contingência offline na Bahia: duas vias completas, sem forma resumida (RICMS-BA, art. 107-G, I).
  const vias = Math.max(1, d.vias ?? 1);
  return (
    <>
      {Array.from({ length: vias }, (_, i) => (
        <CupomVia key={i} d={d} via={vias > 1 ? (i === 0 ? "1ª VIA - CONSUMIDOR" : "2ª VIA - ESTABELECIMENTO") : ""} quebra={i > 0} formatos={formatos} />
      ))}
    </>
  );
}

function CupomVia({ d, via, quebra, formatos = FORMATOS_PADRAO }: { d: DanfeDados; via: string; quebra: boolean; formatos?: FormatosGerais }) {
  const emitente = d.emitente;
  return (
    <div className={d.rtc ? "cupom danfe-cupom danfe-rtc" : "cupom danfe-cupom"} data-testid="danfe-cupom" style={quebra ? { breakBefore: "page" } : undefined}>
      <div className="c">
        <b>{emitente.fantasia || emitente.nome}</b>
        <div>CNPJ {formatDoc(emitente.documento)}</div>
        <div>{endereco(emitente)}</div>
      </div>
      <hr />
      <div className="c">
        <b>DANFE NFC-e</b>
        <div>Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica</div>
        {via && <b data-testid="danfe-via">{via}</b>}
      </div>
      {d.aviso && (
        <div className="c danfe-faixa" data-testid="danfe-aviso">
          {d.aviso}
        </div>
      )}
      <hr />
      {d.itens.map((it) => (
        <div key={it.ordem}>
          <div>
            {it.ordem} {it.codigo && `${it.codigo} `}
            {it.descricao}
          </div>
          <div className="l">
            <span>
              {formatos.qtd(it.quantidade)} {it.unidade} × {formatos.valorUnit(it.valor_unit)}
            </span>
            <span>{fmt(it.valor_total)}</span>
          </div>
        </div>
      ))}
      <hr />
      <div className="l">
        <span>Qtd. total de itens</span>
        <span>{d.itens.length}</span>
      </div>
      {num(d.totais.desconto) > 0 && (
        <div className="l">
          <span>Desconto</span>
          <span>− {fmt(d.totais.desconto)}</span>
        </div>
      )}
      <div className="l g">
        <span>TOTAL R$</span>
        <span>{fmt(d.totais.total)}</span>
      </div>
      {d.pagamentos.map((p, i) => (
        <div className="l" key={i}>
          <span>{p.forma}</span>
          <span>{fmt(p.valor)}</span>
        </div>
      ))}
      {d.pagamentos.some((p) => num(p.troco) > 0) && (
        <div className="l">
          <span>Troco</span>
          <span>{fmt(d.pagamentos.reduce((s, p) => s + num(p.troco), 0).toFixed(2))}</span>
        </div>
      )}
      {num(d.totais.tributos) > 0 && <div style={{ marginTop: 4 }}>Tributos totais incidentes (Lei 12.741/12): R$ {fmt(d.totais.tributos)}</div>}
      {!d.rtc && d.totais.ibscbs && <div style={{ marginTop: 4 }}>IBS: R$ {fmt(d.totais.ibscbs.ibs)} · CBS: R$ {fmt(d.totais.ibscbs.cbs)} (base R$ {fmt(d.totais.ibscbs.base)})</div>}
      {d.rtc && ([
        ["Base do IBS/CBS", d.rtc.base], ["Valor total do IBS", (d.rtc.ibs_sn || d.rtc.cbs_sn) && !d.rtc.ibs_uf ? "" : d.rtc.ibs], ...camposRTC(d.rtc),
      ]).map(([rotulo, valor]) => valor && (
        <div className="l" key={rotulo}><span>{rotulo}</span><span>{brl(valor)}</span></div>
      ))}
      <hr />
      <div className="c">
        NFC-e nº {d.numero} · Série {d.serie}
        <br />
        {dataHoraBR(d.emissao)}
      </div>
      {d.url_consulta && <div className="c">Consulte pela chave de acesso em {d.url_consulta}</div>}
      {d.chave && (
        <div className="c mono" style={{ wordBreak: "break-all" }} data-testid="danfe-chave">
          {d.chave_formatada}
        </div>
      )}
      <div className="c">Consumidor: {d.destinatario ? `${d.destinatario.nome} ${formatDoc(d.destinatario.documento)}` : "não identificado"}</div>
      {d.protocolo && (
        <div className="c">
          Protocolo de autorização: {d.protocolo}
          {d.autorizada_em && <br />}
          {d.autorizada_em && dataHoraBR(d.autorizada_em)}
        </div>
      )}
      {d.qrcode && (
        <div className="c" style={{ marginTop: 6 }}>
          <img src={qrDataURL(d.qrcode)} width={150} height={150} alt="QR Code da NFC-e" data-testid="danfe-qrcode" />
        </div>
      )}
      <Garantia d={d} />
    </div>
  );
}

export function DanfeDoc({ d, formatos = FORMATOS_PADRAO }: { d: DanfeDados; formatos?: FormatosGerais }) {
  return d.modelo === 65 ? <DanfeCupom d={d} formatos={formatos} /> : <DanfeA4 d={d} formatos={formatos} />;
}

const barra = (token?: string) => (
  <div className={token ? "doc-bar danfe-bar-publica" : "doc-bar"}>
    <button className="btn primary" onClick={() => imprimirDocumento()}>
      <Printer className="ic" />
      Imprimir ou salvar em PDF
    </button>
    {token && (
      <a className="btn ghost" href={`/v1/publico/notas/${encodeURIComponent(token)}/danfe/pdf`} download>
        <DownloadSimple className="ic" />
        Baixar PDF
      </a>
    )}
  </div>
);

/** Link público do DANFE (sem login): o cliente abre pelo e-mail ou pelo link. */
export function DanfePublico({ token }: { token: string }) {
  const r = useQuery({
    queryKey: ["danfe-publico", token],
    queryFn: () => chamarPublico(clientePublico.GET("/publico/notas/{token}/danfe", { params: { path: { token } } })),
    retry: false,
  });
  useEffect(() => {
    if (r.data) document.title = `DANFE nº ${r.data.numero} · ${r.data.emitente.fantasia || r.data.emitente.nome}`;
  }, [r.data]);
  if (r.isLoading) return <Spinner />;
  // DUP-89: 404 e token cortado (422, o Huma valida o tamanho: `httpapi.TokenLink`) são «Link não encontrado»; o 410 mostra o mesmo cartão com o texto do link expirado; outra falha (rede, 500, 429) tem «Tentar de novo»
  if (estadoDaLista(r, false) === "erro" && !linkSemDocumento(r.error))
    return (
      <div className="pub">
        <ErroCarregar q={r} oque="a nota" />
      </div>
    );
  if (!r.data)
    return (
      <div className="pub">
        <CartaoLinkPublico erro={r.error} texto="Este link não existe mais ou expirou. Solicite um novo à loja." />
      </div>
    );
  return (
    <div className="pub">
      {barra(token)}
      <DanfeDoc d={r.data} />
    </div>
  );
}

/** Impressão (com login) de um ou vários DANFEs: /imprimir/danfe?modelo=55&ids=a,b */
export function DanfeImpressao() {
  const q = new URLSearchParams(location.search);
  const modelo = q.get("modelo") === "65" ? 65 : 55;
  const ids = (q.get("ids") ?? "").split(",").filter(Boolean);
  const formatos = useFormatosGerais();
  const docs = useQueries({
    queries: ids.map((id) => ({
      queryKey: ["danfe", modelo, id],
      queryFn: () => api.call(api.client.GET(`/fiscal/${modelo === 65 ? "nfce" : "nfe"}/{id}/danfe` as "/fiscal/nfe/{id}/danfe", { params: { path: { id } } })),
    })),
  });
  const prontos = docs.every((d) => !d.isLoading);
  useEffect(() => {
    if (prontos && ids.length && docs.every((d) => d.data)) agendarImpressao(400);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- imprime uma vez, quando fica pronto
  }, [prontos]);
  if (!prontos) return <Spinner />;
  return (
    <div className="pub">
      {barra()}
      {docs.map((d, i) =>
        d.data ? (
          <div key={i} style={{ breakAfter: "page", marginBottom: 24 }}>
            <DanfeDoc d={d.data} formatos={formatos} />
          </div>
        ) : erroDoDetalhe(d) ? (
          <ErroCarregar key={i} q={d} oque="o DANFE" />
        ) : (
          <div key={i} className="empty">
            DANFE não encontrado.
          </div>
        ),
      )}
    </div>
  );
}

