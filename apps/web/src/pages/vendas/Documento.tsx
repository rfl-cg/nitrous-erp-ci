import { imprimirDocumento, modoToque, escolherDocumento } from "../../lib/documentos";
import { type Schemas } from "@nitrous/api-client";
import { Printer } from "@phosphor-icons/react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { brl, formatDoc } from "../../lib/format";
import { chamarPublico, clientePublico, linkSemDocumento } from "../../lib/publico";
import { ler, gravar } from "../../lib/armazenamento";
import { api, MARCA_EQUIPE } from "../../lib/session";
import { Spinner } from "../../ui/ui";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { CartaoLinkPublico } from "../../ui/CartaoLinkPublico";
import { dataBRd, useConfigVendas, type Etapa } from "./comum";
import { fmtData } from "../../lib/datas";
import { qtd } from "../../lib/numeros";
import "./vendas.css";
import "./cupom.css";

type Doc = Schemas["PedidoPublico"];

/** O documento como sai para o cliente: na impressão A4 e no link. Respeita "o que aparece nos documentos". */
export function Documento({ d, fonte, escolher, ocupado }: { d: Doc; fonte?: number; escolher?: (ordem: number, aceito: boolean) => void; ocupado?: boolean }) {
  const c = new Set(d.colunas);
  const prods = d.itens.filter((i) => i.tipo === "produto");
  const servs = d.itens.filter((i) => i.tipo === "servico");
  const titulo = d.etapa === "orcamento" ? "Orçamento" : "Pedido de venda";
  const tabela = (itens: Doc["itens"], servico: boolean) => (
    <div className="doc-rolagem">
    <table aria-label={servico ? "Serviços" : "Produtos"}>
      <thead>
        <tr>
          {c.has("numero_item") && <th style={{ width: 28 }}>#</th>}
          {!servico && c.has("codigo") && <th>Código</th>}
          <th>{servico ? "Serviço" : "Produto"}</th>
          {!servico && c.has("ncm") && <th>NCM</th>}
          <th className="r">Qtd.</th>
          {!servico && c.has("unidade") && <th>Un.</th>}
          {c.has("valor_unitario") && <th className="r">Valor unit.</th>}
          <th className="r">Desconto</th>
          {c.has("subtotal") && <th className="r">Subtotal</th>}
        </tr>
      </thead>
      <tbody>
        {itens.map((it, i) => (
          <tr key={i} className={it.opcional && !it.aceito ? "opc-fora" : undefined}>
            {c.has("numero_item") && <td>{i + 1}</td>}
            {!servico && c.has("codigo") && <td>{it.codigo}</td>}
            <td>
              {it.foto ? (
                <div className="it-foto">
                  <img src={it.foto} alt={it.nome} loading="lazy" />
                  <div>
                    {it.nome}
                    {it.detalhes && <div style={{ color: "#666", fontSize: ".9em" }}>{it.detalhes}</div>}
                  </div>
                </div>
              ) : (
                <>
                  {it.nome}
                  {it.detalhes && <div style={{ color: "#666", fontSize: ".9em" }}>{it.detalhes}</div>}
                </>
              )}
              {it.opcional && escolher && (
                <label className="opc-escolha no-print">
                  <input type="checkbox" checked={it.aceito} disabled={ocupado} onChange={(e) => escolher(it.ordem, e.target.checked)} />
                  <span>Opcional: incluir no pedido</span>
                </label>
              )}
              {it.opcional && <div className={escolher ? "opc-marca so-impressao" : "opc-marca"}>Opcional · {it.aceito ? "incluído no total" : "fora do total"}</div>}
              {it.garantia_ate && <div style={{ color: "#666", fontSize: ".9em" }}>Garantia válida até {dataBRd(it.garantia_ate)}</div>}
            </td>
            {!servico && c.has("ncm") && <td>{it.ncm}</td>}
            <td className="r">{qtd(it.quantidade)}</td>
            {!servico && c.has("unidade") && <td>{it.unidade}</td>}
            {c.has("valor_unitario") && <td className="r">{brl(it.valor_unit)}</td>}
            <td className="r">{Number(it.desconto) > 0 ? brl(it.desconto) : "—"}</td>
            {c.has("subtotal") && <td className="r">{brl(it.subtotal)}</td>}
          </tr>
        ))}
      </tbody>
    </table>
    </div>
  );
  return (
    <article className="doc" style={fonte ? ({ "--doc-fonte": `${fonte}px` } as React.CSSProperties) : undefined} data-testid="documento">
      {d.proposta?.capa && (
        <section className="capa" data-testid="proposta-capa">
          {d.logo && <img src={d.logo} alt="Logomarca da empresa" className="capa-logo" />}
          <h1>{d.proposta.capa_titulo}</h1>
          {d.proposta.capa_texto && <p className="capa-texto">{d.proposta.capa_texto}</p>}
          <dl className="capa-dados">
            <dt>Para</dt>
            <dd>{d.cliente_nome}</dd>
            <dt>{titulo}</dt>
            <dd>
              nº {d.numero} · {dataBRd(d.data)}
            </dd>
            {d.validade && (
              <>
                <dt>Validade</dt>
                <dd>{d.validade}</dd>
              </>
            )}
            {d.vendedor_nome && (
              <>
                <dt>Vendedor</dt>
                <dd>{d.vendedor_nome}</dd>
              </>
            )}
          </dl>
          <small>{d.empresa}</small>
        </section>
      )}
      <div className="cab">
 {d.logo && <img src={d.logo} alt="Logomarca da empresa" style={{maxWidth:160,maxHeight:70,objectFit:"contain"}} />}
        <div>
          <h1>{d.empresa}</h1>
          <small>{d.loja_nome}</small>
          {d.loja_cnpj && <small>CNPJ {formatDoc(d.loja_cnpj)}</small>}
        </div>
        <div style={{ textAlign: "right" }}>
          <h1>
            {titulo} nº {d.numero}
          </h1>
          <small>Data: {dataBRd(d.data)}</small>
          {d.validade && <small>Validade: {d.validade}</small>}
          {d.prazo_entrega && <small>Previsão de entrega: {dataBRd(d.prazo_entrega)}</small>}
          {d.situacao && <span className={`sit sit-${d.situacao.cor}`}>{d.situacao.nome}</span>}
        </div>
      </div>
      <h2>Cliente</h2>
      <div>
        <b>{d.cliente_nome}</b>
        {d.cliente_documento && <> · {formatDoc(d.cliente_documento)}</>}
        {d.aos_cuidados && <div>Aos cuidados de: {d.aos_cuidados}</div>}
        {d.vendedor_nome && <div>Vendedor: {d.vendedor_nome}</div>}
      </div>
      {d.introducao && <p className="intro">{d.introducao}</p>}
      {prods.length > 0 && (
        <>
          <h2>Produtos</h2>
          {tabela(prods, false)}
        </>
      )}
      {servs.length > 0 && (
        <>
          <h2>Serviços</h2>
          {tabela(servs, true)}
        </>
      )}
      <div className="tot">
        {prods.length > 0 && (
          <div>
            <span>Produtos</span>
            <span>{brl(d.total_produtos)}</span>
          </div>
        )}
        {servs.length > 0 && (
          <div>
            <span>Serviços</span>
            <span>{brl(d.total_servicos)}</span>
          </div>
        )}
        {Number(d.frete) > 0 && (
          <div>
            <span>Frete</span>
            <span>{brl(d.frete)}</span>
          </div>
        )}
        {Number(d.desconto) > 0 && (
          <div>
            <span>Desconto</span>
            <span>− {brl(d.desconto)}</span>
          </div>
        )}
        {d.total && (
          <div className="g">
            <span>Total</span>
            <span>{brl(d.total)}</span>
          </div>
        )}
      </div>
      {d.parcelas.length > 0 && (
        <>
          <h2>Pagamento · {d.condicao === "parcelado" ? "parcelado" : "à vista"}</h2>
          <table aria-label="Pagamento">
            <tbody>
              {d.parcelas.map((p) => (
                <tr key={p.numero}>
                  <td>
                    {p.numero}/{d.parcelas.length}
                  </td>
                  <td>{dataBRd(p.vencimento)}</td>
                  <td>{p.forma}</td>
                  <td className="r">{brl(p.valor)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
      {(d.transportadora || d.endereco_entrega) && (
        <>
          <h2>Entrega</h2>
          {d.transportadora && <div>Transportadora: {d.transportadora}</div>}
          {d.endereco_entrega && (
            <div>
              {[d.endereco_entrega.logradouro, d.endereco_entrega.numero, d.endereco_entrega.complemento].filter(Boolean).join(", ")} · {d.endereco_entrega.bairro} · {d.endereco_entrega.cidade}/{d.endereco_entrega.uf} {d.endereco_entrega.cep && `· CEP ${d.endereco_entrega.cep}`}
            </div>
          )}
        </>
      )}
      {d.campos_extras.length > 0 && (
        <>
          <h2>Informações adicionais</h2>
          {d.campos_extras.map((x) => (
            <div key={x.nome}>
              {x.nome}: {x.valor}
            </div>
          ))}
        </>
      )}
      {d.assinatura?.texto && <p role="status">{d.assinatura.texto}</p>}
      {d.observacoes && (
        <>
          <h2>Observações</h2>
          <p className="obs">{d.observacoes}</p>
        </>
      )}
      {d.proposta?.condicoes && (
        <>
          <h2>Condições comerciais</h2>
          <p className="obs" data-testid="proposta-condicoes">
            {d.proposta.condicoes}
          </p>
        </>
      )}
    </article>
  );
}

/**
 * CRM-G12: avisa o servidor que uma PESSOA abriu a proposta. O GET do documento não conta (robôs de e-mail e pré-visualizações fazem
 * GET, mas não rodam esta página). O sinal sai quando o visitante interage (rolar, tocar, mexer o mouse, teclar) ou depois de 8 s com
 * a aba visível, uma vez por sessão do navegador; a sessão é um identificador aleatório que só o servidor transforma em hash.
 * Quem trabalha no ERP (navegador com a marca de equipe, como o vendedor conferindo o link) não gera abertura.
 */
function useSinalDeAbertura(token: string, ativo: boolean) {
  useEffect(() => {
    if (!ativo) return;
    if (ler("local", MARCA_EQUIPE)) return;
    const novoId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) => x.toString(16).padStart(2, "0")).join("");
    let sessao = ler("sessao", "nitrous-visita") ?? "";
    if (!sessao) {
      sessao = novoId();
      gravar("sessao", "nitrous-visita", sessao); // sem armazenamento: uma sessão por carregamento da página
    }
    if (sessao.length < 16) return;
    let enviado = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const eventos = ["pointermove", "pointerdown", "scroll", "keydown", "touchstart"] as const;
    const enviar = () => {
      if (enviado || document.visibilityState !== "visible") return;
      enviado = true;
      limpar();
      // melhor-esforço: o sinal de abertura não muda o que o visitante faz; se falhar, a próxima visita avisa
      void chamarPublico(clientePublico.POST("/publico/pedidos/{token}/abertura", { params: { path: { token } }, body: { sessao }, keepalive: true })).catch(() => undefined);
    };
    const limpar = () => {
      eventos.forEach((e) => window.removeEventListener(e, enviar));
      document.removeEventListener("visibilitychange", aoMudarVisibilidade);
      if (timer) clearTimeout(timer);
    };
    const aoMudarVisibilidade = () => {
      if (document.visibilityState === "hidden" && timer) clearTimeout(timer);
      else if (!enviado) timer = setTimeout(enviar, 8000);
    };
    eventos.forEach((e) => window.addEventListener(e, enviar, { passive: true, once: false }));
    document.addEventListener("visibilitychange", aoMudarVisibilidade);
    timer = setTimeout(enviar, 8000);
    return limpar;
  }, [token, ativo]);
}

/** Página que o cliente abre pelo link (sem login): proposta ou cobrança. */
export function PedidoPublico({ token }: { token: string }) {
  const r = useQuery({
    queryKey: ["pedido-publico", token],
    queryFn: () => chamarPublico(clientePublico.GET("/publico/pedidos/{token}", { params: { path: { token } } })),
    retry: false,
  });
  useEffect(() => {
    if (r.data) document.title = `${r.data.etapa === "orcamento" ? "Orçamento" : "Pedido"} nº ${r.data.numero} · ${r.data.empresa}`;
  }, [r.data]);
  const qc = useQueryClient();
  const [erroOpc, setErroOpc] = useState("");
  const escolha = useMutation({
    mutationFn: (v: { ordem: number; aceito: boolean }) =>
      chamarPublico(
        clientePublico.PUT("/publico/pedidos/{token}/opcionais", { params: { path: { token } }, body: { escolhas: [v] } }),
        "Não foi possível atualizar a escolha. Tente novamente.",
      ),
    onMutate: () => setErroOpc(""),
    onSuccess: (doc) => qc.setQueryData(["pedido-publico", token], doc),
    onError: (err) => setErroOpc(err instanceof Error ? err.message : "Não foi possível atualizar a escolha."),
  });
  useSinalDeAbertura(token, !!r.data && r.data.etapa === "orcamento");
  if (r.isLoading) return <Spinner />;
  // DUP-89: 404 e token cortado (422, o Huma valida o tamanho: `httpapi.TokenLink`) são «Link não encontrado»; o 410 mostra o mesmo cartão com o texto do link expirado; outra falha (rede, 500, 429) tem «Tentar de novo»
  if (estadoDaLista(r, false) === "erro" && !linkSemDocumento(r.error))
    return (
      <div className="pub">
        <ErroCarregar q={r} oque="o documento" />
      </div>
    );
  if (!r.data)
    return (
      <div className="pub">
        <CartaoLinkPublico erro={r.error} texto="Este documento não existe mais ou o link está incompleto. Fale com quem enviou." />
      </div>
    );
  return (
    <div className="pub">
      <div className="doc-bar">
        {modoToque() && <button className="btn" onClick={() => escolherDocumento({ texto: window.location.href })}>Compartilhar</button>}
        <button className="btn" onClick={() => modoToque() ? escolherDocumento({ imprimir: () => window.print(), texto: window.location.href }) : imprimirDocumento()}>
          <Printer className="ic" />
          Imprimir ou salvar em PDF
        </button>
      </div>
      <Documento d={r.data} escolher={r.data.etapa === "orcamento" ? (ordem, aceito) => escolha.mutate({ ordem, aceito }) : undefined} ocupado={escolha.isPending} />
      {erroOpc && <p role="alert" className="no-print">{erroOpc}</p>}
      {r.data.assinatura.pode_assinar && <Aceite token={token} assinatura={r.data.assinatura} atualizar={() => { void r.refetch(); }} />}
    </div>
  );
}

/** Impressão (com login) de um ou vários documentos: /imprimir/orcamento?ids=a,b */
export function Impressao({ etapa }: { etapa: Etapa }) {
  const ids = (new URLSearchParams(location.search).get("ids") ?? "").split(",").filter(Boolean);
  // erro-silencioso: só traz a fonte do A4 (sem ela vale a padrão) e cada documento mostra o próprio erro (ErroCarregar)
  const cfg = useConfigVendas();
  const docs = useQueries({
    queries: ids.map((id) => ({
      queryKey: ["impressao", etapa, id],
      queryFn: () => api.call(api.client.GET(`/${etapa === "venda" ? "vendas" : "orcamentos"}/{id}/impressao` as "/vendas/{id}/impressao", { params: { path: { id } } })),
    })),
  });
  const prontos = docs.every((d) => !d.isLoading);
  useEffect(() => {
    if (prontos && ids.length && docs.every((d) => d.data)) setTimeout(() => { if (!modoToque()) window.print(); }, 300);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- imprime uma vez, quando fica pronto
  }, [prontos]);
  if (!prontos) return <Spinner />;
  return (
    <div className="pub">
      <div className="doc-bar">
        <button className="btn primary" onClick={() => modoToque() ? escolherDocumento({ imprimir: () => window.print(), texto: window.location.href }) : imprimirDocumento()}>
          <Printer className="ic" />
          Imprimir
        </button>
      </div>
      {docs.map((d, i) => (d.data ? <div key={i} style={{ breakAfter: "page", marginBottom: 24 }}><Documento d={d.data} fonte={cfg.data?.fonte_a4} /></div> : erroDoDetalhe(d) ? <ErroCarregar key={i} q={d} oque="o documento" /> : <div key={i} className="empty">Documento não encontrado.</div>))}
    </div>
  );
}

/** Cupom para impressora térmica (80 mm). ?presente=1 sai sem valores (cupom de presente). */
export function Cupom() {
  const q = new URLSearchParams(location.search);
  const id = q.get("id") ?? "";
  const presente = q.get("presente") === "1";
  const cfg = useConfigVendas();
  const d = useQuery({ queryKey: ["impressao", "venda", id], queryFn: () => api.call(api.client.GET("/vendas/{id}/impressao", { params: { path: { id } } })), enabled: !!id });
  useEffect(() => {
    if (d.data && cfg.data) setTimeout(() => { if (!modoToque()) window.print(); }, 300);
  }, [d.data, cfg.data]);
  if (d.isLoading || cfg.isLoading) return <Spinner />;
  if (erroDoDetalhe(d)) return <ErroCarregar q={d} oque="a venda" />;
  if (!d.data) return <div className="empty">Venda não encontrada.</div>;
  if (estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="a configuração do cupom" />;
  const v = d.data;
  const rodape = (cfg.data?.texto_cupom || "OBRIGADO E VOLTE SEMPRE!").split("\n");
  return (
    <div className="cupom" style={{ "--cupom-fonte": `${cfg.data?.fonte_cupom ?? 10}px` } as React.CSSProperties} data-testid="cupom">
      <div className="c">
        <b>{v.empresa}</b>
        <div>{v.loja_nome}</div>
        {v.loja_cnpj && <div>CNPJ {formatDoc(v.loja_cnpj)}</div>}
      </div>
      <hr />
      <div className="c">{presente ? "CUPOM DE PRESENTE" : "CUPOM NÃO FISCAL"}</div>
      <div className="l">
        <span>Venda nº {v.numero}</span>
        <span>{dataBRd(v.data)}</span>
      </div>
      {v.cliente_nome && <div>Cliente: {v.cliente_nome}</div>}
      {v.vendedor_nome && <div>Vendedor: {v.vendedor_nome}</div>}
      <hr />
      {v.itens.map((it, i) => (
        <div key={i}>
          <div>{it.nome}</div>
          {it.garantia_ate && <div>Garantia até {dataBRd(it.garantia_ate)}</div>}
          <div className="l">
            <span>
              {qtd(it.quantidade)} {it.unidade}
              {!presente && ` × ${brl(it.valor_unit)}`}
            </span>
            {!presente && <span>{brl(it.subtotal)}</span>}
          </div>
        </div>
      ))}
      {!presente && (
        <>
          <hr />
          {Number(v.desconto) > 0 && (
            <div className="l">
              <span>Desconto</span>
              <span>− {brl(v.desconto)}</span>
            </div>
          )}
          <div className="l g">
            <span>TOTAL</span>
            <span>{brl(v.total)}</span>
          </div>
          {v.parcelas.map((p) => (
            <div className="l" key={p.numero}>
              <span>{p.forma || "Pagamento"}</span>
              <span>{brl(p.valor)}</span>
            </div>
          ))}
        </>
      )}
      <hr />
      {rodape.map((l, i) => (
        <div className="c" key={i}>
          {l}
        </div>
      ))}
    </div>
  );
}

/** Comprovante do vale-compra: /imprimir/vale?id=...  (A4 por padrão; ?formato=cupom sai na térmica de 80 mm). */
export function ValeImpressao() {
  const q = new URLSearchParams(location.search);
  const id = q.get("id") ?? "";
  const cupom = q.get("formato") === "cupom";
  const cfg = useConfigVendas();
  const d = useQuery({ queryKey: ["vale-comprovante", id], queryFn: () => api.call(api.client.GET("/vales-compra/{id}/comprovante", { params: { path: { id } } })), enabled: !!id });
  useEffect(() => {
    if (d.data && cfg.data) setTimeout(() => { if (!modoToque()) window.print(); }, 300);
  }, [d.data, cfg.data]);
  if (d.isLoading || cfg.isLoading) return <Spinner />;
  if (erroDoDetalhe(d)) return <ErroCarregar q={d} oque="o vale-compra" />;
  if (!d.data) return <div className="empty">Vale-compra não encontrado.</div>;
  if (estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="a configuração do comprovante" />;
  const v = d.data;
  const qr = <div className="vale-qr" aria-label={`QR Code do vale ${v.codigo}`} dangerouslySetInnerHTML={{ __html: v.qr_svg }} />;
  const situacao = v.situacao === "ativo" ? "Com saldo" : v.situacao === "usado" ? "Usado" : v.situacao === "vencido" ? "Vencido" : "Cancelado";
  const barra = (
    <div className="doc-bar">
      <button className="btn primary" onClick={() => modoToque() ? escolherDocumento({ imprimir: () => window.print(), texto: window.location.href }) : imprimirDocumento()}>
        <Printer className="ic" />
        Imprimir
      </button>
    </div>
  );
  if (cupom)
    return (
      <div className="pub">
        {barra}
        <div className="cupom vale-cupom" style={{ "--cupom-fonte": `${cfg.data?.fonte_cupom ?? 10}px` } as React.CSSProperties} data-testid="vale-cupom">
          <div className="c">
            <b>{v.empresa}</b>
            <div>{v.loja_nome}</div>
            {v.loja_cnpj && <div>CNPJ {formatDoc(v.loja_cnpj)}</div>}
          </div>
          <hr />
          <div className="c">VALE-COMPRA</div>
          <div className="c g" data-testid="vale-codigo">{v.codigo}</div>
          <div className="c">{qr}</div>
          <div className="l g">
            <span>VALOR</span>
            <span>{brl(v.valor_inicial)}</span>
          </div>
          {v.saldo !== v.valor_inicial && (
            <div className="l">
              <span>Saldo</span>
              <span>{brl(v.saldo)}</span>
            </div>
          )}
          <div>Cliente: {v.cliente_nome || "Avulso (qualquer pessoa)"}</div>
          <div>{v.validade}</div>
          <div>Emitido em {fmtData(v.emitido_em)}</div>
          {v.devolucao_codigo != null && <div>Troca/devolução nº {v.devolucao_codigo}</div>}
          <hr />
          <div className="c">Apresente o código ou o QR Code no caixa. Não é documento fiscal.</div>
        </div>
      </div>
    );
  return (
    <div className="pub">
      {/* o cupom.css fixa a página em 80 mm; no A4 a folha volta ao tamanho padrão */}
      <style>{"@media print { @page { size: A4; margin: 12mm; } }"}</style>
      {barra}
      <article className="doc vale-doc" data-testid="vale-documento">
        <div className="cab">
          {v.logo && <img src={v.logo} alt="Logomarca da empresa" style={{ maxWidth: 160, maxHeight: 70, objectFit: "contain" }} />}
          <div>
            <h1>{v.empresa}</h1>
            <small>{v.loja_nome}</small>
            {v.loja_cnpj && <small>CNPJ {formatDoc(v.loja_cnpj)}</small>}
          </div>
          <div style={{ textAlign: "right" }}>
            <h1>Vale-compra</h1>
            <small>Emitido em {fmtData(v.emitido_em)}</small>
            <small>{situacao}</small>
          </div>
        </div>
        <div className="vale-meio">
          <div>
            <h2>Código</h2>
            <div className="vale-codigo-grande" data-testid="vale-codigo">{v.codigo}</div>
            <h2>Valor</h2>
            <div className="vale-valor">{brl(v.valor_inicial)}</div>
            {v.saldo !== v.valor_inicial && <div>Saldo atual: {brl(v.saldo)}</div>}
          </div>
          {qr}
        </div>
        <h2>Cliente</h2>
        <div>
          <b>{v.cliente_nome || "Avulso"}</b>
          {!v.cliente_nome && " · qualquer pessoa pode usar"}
        </div>
        <h2>Validade</h2>
        <div>{v.validade}</div>
        {v.devolucao_codigo != null && (
          <>
            <h2>Origem</h2>
            <div>Troca ou devolução nº {v.devolucao_codigo}</div>
          </>
        )}
        <p className="obs" style={{ marginTop: 24 }}>Apresente este comprovante, o código ou o QR Code no caixa e escolha a forma de pagamento Vale-compra. Não é documento fiscal.</p>
      </article>
    </div>
  );
}

function Aceite({ token, assinatura, atualizar }: { token: string; assinatura: Schemas["AssinaturaDoc"]; atualizar: () => void }) {
  const [nome, setNome] = useState("");
  const [concordo, setConcordo] = useState(false);
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  return <form className="doc aceite no-print" onSubmit={async e => {
    e.preventDefault(); setEnviando(true); setErro("");
    try {
      await chamarPublico(
        clientePublico.POST("/publico/pedidos/{token}/assinar", { params: { path: { token } }, body: { nome, concordo, hash: assinatura.hash_atual } }),
        "Não foi possível assinar. Confira os dados e tente novamente.",
      );
      atualizar();
    } catch (err) { setErro(err instanceof Error ? err.message : "Não foi possível assinar."); }
    finally { setEnviando(false); }
  }}>
    <h2>Aceite eletrônico</h2>
    <label>Nome completo<input required maxLength={120} value={nome} onChange={e => setNome(e.target.value)} /></label>
    <label><input type="checkbox" required checked={concordo} onChange={e => setConcordo(e.target.checked)} />Li e concordo com este documento</label>
    {erro && <p role="alert">{erro}</p>}
    <button className="btn primary" disabled={enviando}>{enviando ? "Assinando..." : "Aceitar e assinar"}</button>
  </form>;
}
