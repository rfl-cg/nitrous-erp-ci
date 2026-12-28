import { msgErro, msgErroLeitura } from "../../lib/erro";
import { ArrowsClockwise, ClipboardText, DownloadSimple, MagnifyingGlass, Printer, Truck, Warning } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { modoToque } from "../../lib/documentos";
import { abrirBlobEmAba, nomeDoCabecalho, salvarArquivo, diaHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Input, Modal, Select, Spinner, useToast } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { CanaisPagina, MarcaCanal, NOME_CANAL, Selo, POR_PAGINA, Paginas, useContas } from "./comum";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { ComMicrofone } from "../../ui/Microfone";

// CV-10: aba «Etiquetas». Pedidos com envio, filtros por situação, canal e período, etiquetas em lote (PDF ou ZPL) e a lista de separação.

type PedidoEtq = Schemas["PedidoEtiqueta"];
type Lote = Schemas["LoteEtiqueta"];
type Falha = Schemas["FalhaEtiqueta"];
type Separacao = Schemas["ListaSeparacao"];

const FILTROS = [
  { v: "a_imprimir", t: "A imprimir" },
  { v: "geradas", t: "Geradas" },
  { v: "impressas", t: "Impressas" },
  { v: "com_erro", t: "Com erro" },
  { v: "", t: "Todos" },
] as const;
type Filtro = (typeof FILTROS)[number]["v"];
const MAX_LOTE = 200;

const ESTADO: Record<PedidoEtq["etiqueta"], { texto: string; tom: "ok" | "wait" | "cancel" | "draft" | "info" }> = {
  a_imprimir: { texto: "A imprimir", tom: "draft" },
  gerada: { texto: "Gerada, pendente de impressão", tom: "info" },
  impressa: { texto: "Impressa", tom: "ok" },
  erro: { texto: "Com erro", tom: "cancel" },
};

/** Abre o PDF numa aba para imprimir (computador); no toque, entrega ao seletor de documentos do aparelho. */
function abrirParaImprimir(blob: Blob, nome: string) {
  if (modoToque()) return salvarArquivo(blob, nome);
  abrirBlobEmAba(blob, { seBloqueada: () => salvarArquivo(blob, nome) });
}

function ResultadoEtiquetas({ r, formato, onRepetir, onFechar }: { r: Schemas["GerarEtiquetasOut"] | null; formato: string; onRepetir: (ids: string[]) => void; onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [marcados, setMarcados] = useState<string[]>([]);
  useReiniciarAoTrocar(r, () => { setMarcados([]); });
  const baixar = useMutation({
    mutationFn: async ({ lote, imprimir }: { lote: Lote; imprimir: boolean }) => {
      const { blob, nome } = await api.download(`/canais/pedidos/etiquetas/${lote.id}/arquivo`);
      return { blob, nome, imprimir };
    },
    onSuccess: ({ blob, nome, imprimir }) => (imprimir && /\.pdf$/i.test(nome) ? abrirParaImprimir(blob, nome) : salvarArquivo(blob, nome)),
    onError: (e) => toast(msgErro(e)),
  });
  const marcar = useMutation({
    mutationFn: (lote: Lote) => api.call(api.client.POST("/canais/pedidos/etiquetas/{id}/impressas", { params: { path: { id: lote.id } } })),
    onSuccess: (_, lote) => {
      setMarcados((m) => [...m, lote.id]);
      toast("Etiquetas marcadas como impressas.");
      qc.invalidateQueries({ queryKey: ["canais", "etiquetas"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  const falhas: Falha[] = r?.falhas ?? [];
  const repetiveis = falhas.filter((f) => f.repetir);
  const rotulo = (c: Falha["codigo"]) => ({ ja_impressa: "Já impressa", sem_envio: "Sem envio", cancelado: "Cancelado", nao_liberada: "Não liberada", canal: "Falha do canal", reconectar: "Reconectar a conta", sem_suporte: "Sem suporte" })[c];
  return (
    <Modal open={!!r} onClose={onFechar} title="Etiquetas de envio" footer={<button className="btn primary" onClick={onFechar} data-testid="etiquetas-fechar">Fechar</button>}>
      <div className="cv-form" data-testid="etiquetas-resultado">
        {r && r.lotes.length === 0 && <p className="cv-muted">Nenhuma etiqueta foi gerada. Veja abaixo o motivo de cada pedido.</p>}
        {r?.lotes.map((l) => (
          <div key={l.id} className="cv-nfe" data-testid="etiquetas-lote" data-qtd={l.qtd} data-lote={l.id}>
            <div className="cv-nfe-cab">
              <b>{l.qtd} {l.qtd === 1 ? "etiqueta" : "etiquetas"} · {l.formato.toUpperCase()}</b>
              {marcados.includes(l.id) ? <Selo tom="ok">Impressas</Selo> : <Selo tom="info">{NOME_CANAL[l.canal] ?? l.canal}</Selo>}
            </div>
            <small>{l.nome} · disponível até {diaHoraBR(l.expira_em)}</small>
            <div className="cv-acoes-linha">
              {l.formato === "pdf" && <Button className="primary sm" carregando={baixar.isPending} onClick={() => baixar.mutate({ lote: l, imprimir: true })} data-testid="etiquetas-imprimir"><Printer className="ic" />Abrir para imprimir</Button>}
              <Button className="sm" carregando={baixar.isPending} onClick={() => baixar.mutate({ lote: l, imprimir: false })} data-testid="etiquetas-baixar"><DownloadSimple className="ic down" />Baixar {formato === "zpl" || l.formato === "zpl" ? "ZPL" : "PDF"}</Button>
              {!marcados.includes(l.id) && <Button className="sm" carregando={marcar.isPending} onClick={() => marcar.mutate(l)} data-testid="etiquetas-marcar">Marcar como impressas</Button>}
            </div>
          </div>
        ))}
        {falhas.length > 0 && (
          <div className="cv-callout aviso" role="note" data-testid="etiquetas-falhas">
            <Warning className="ic" aria-hidden />
            <div>
              <b>{falhas.length} {falhas.length === 1 ? "pedido não incluído" : "pedidos não incluídos"}:</b>
              {falhas.map((f) => <p key={f.pedido_id} data-codigo={f.codigo}><b>{f.ext_pedido_id}</b> · {rotulo(f.codigo)}. {f.motivo}</p>)}
              {repetiveis.length > 0 && <div className="cv-acoes-linha"><Button className="sm" onClick={() => onRepetir(repetiveis.map((f) => f.pedido_id))} data-testid="etiquetas-repetir"><ArrowsClockwise className="ic" />Tentar novamente os {repetiveis.length} que falharam</Button></div>}
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

function ListaSeparacaoModal({ ids, onFechar }: { ids: string[] | null; onFechar: () => void }) {
  const toast = useToast();
  const lista = useQuery({
    queryKey: ["canais", "separacao", ids],
    enabled: !!ids,
    queryFn: () => api.call(api.client.POST("/canais/pedidos/separacao", { body: { pedido_ids: ids! } })),
  });
  const baixar = useMutation({
    mutationFn: async () => {
      const { blob, response } = await api.callBlob(api.client.POST("/canais/pedidos/separacao/pdf", { body: { pedido_ids: ids! }, parseAs: "blob" }));
      return { blob, nome: nomeDoCabecalho(response.headers, "separacao.pdf") };
    },
    onSuccess: ({ blob, nome }) => abrirParaImprimir(blob, nome),
    onError: (e) => toast(msgErro(e)),
  });
  const l: Separacao | undefined = lista.data;
  return (
    <Modal
      open={!!ids}
      onClose={onFechar}
      wide
      title="Lista de separação"
      footer={
        <>
          <button className="btn" onClick={onFechar} data-testid="separacao-fechar">Fechar</button>
          <Button className="primary" disabled={!l || l.itens.length === 0} carregando={baixar.isPending} onClick={() => baixar.mutate()} data-testid="separacao-pdf"><Printer className="ic" />Abrir PDF para imprimir</Button>
        </>
      }
    >
      <div className="cv-form" data-testid="separacao-lista">
        {lista.isLoading || !l ? (lista.isError ? <p className="cv-erro" role="alert">{msgErroLeitura(lista.error, "Não foi possível concluir. Tente novamente.")}</p> : <Spinner />) : l.itens.length === 0 ? (
          <Empty title="Nada para separar" text="Os pedidos selecionados estão cancelados ou sem itens." />
        ) : (
          <>
            <p className="cv-muted"><b>{l.total_unidades}</b> {l.total_unidades === 1 ? "unidade" : "unidades"} em <b>{l.pacotes.length}</b> {l.pacotes.length === 1 ? "pacote" : "pacotes"}. O local é a loja de origem do produto.</p>
            {l.sem_vinculo > 0 && <div className="cv-callout aviso" role="note"><Warning className="ic" aria-hidden /><div>{l.sem_vinculo} {l.sem_vinculo === 1 ? "linha" : "linhas"} sem produto vinculado ao anúncio (marcadas com «sem vínculo»). Confira pelo título do anúncio.</div></div>}
            <div className="table-wrap">
              <table aria-label="Lista de separação" data-testid="separacao-tabela">
                <thead><tr><th>Local</th><th>Código</th><th>Produto</th><th className="r">Qtd</th><th className="r">Pacotes</th></tr></thead>
                <tbody>
                  {l.itens.map((i) => (
                    <tr key={`${i.loja}-${i.item_id ?? i.codigo}-${i.nome}`} data-testid="separacao-item" data-codigo={i.codigo}>
                      <td>{i.loja}</td>
                      <td className="mono">{i.codigo}</td>
                      <td><CelulaProduto foto={i.foto_id}>{i.nome}{i.localizacao && <small className="muted" data-testid="localizacao"> · {i.localizacao}</small>}{!i.vinculado && <small className="cv-aviso-txt">sem vínculo</small>}</CelulaProduto></td>
                      <td className="r num"><b>{i.qtd}</b></td>
                      <td className="r num">{i.pacotes}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}

export function EtiquetasCanais() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const modo = useModoUI();
  const contas = useContas(can("canais.ver"));
  const [filtro, setFiltro] = useState<Filtro>("a_imprimir");
  const [texto, setTexto] = useState("");
  const [conta, setConta] = useState("");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [pagina, setPagina] = useState(1);
  const [sel, setSel] = useState<string[]>([]);
  const [formato, setFormato] = useState<"pdf" | "zpl">("pdf");
  const [reimprimir, setReimprimir] = useState(false);
  const [resultado, setResultado] = useState<Schemas["GerarEtiquetasOut"] | null>(null);
  const [separar, setSepararIds] = useState<string[] | null>(null);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = useQuery({
    queryKey: ["canais", "etiquetas", filtro, q, conta, de, ate, pagina],
    enabled: can("canais.pedidos.ver"),
    queryFn: () => api.call(api.client.GET("/canais/pedidos/etiquetas", { params: { query: { situacao: filtro || undefined, busca: q || undefined, conta_id: conta || undefined, de: de || undefined, ate: ate || undefined, page: pagina, per_page: POR_PAGINA } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });
  useReiniciarAoTrocar([filtro, q, conta, de, ate], () => { setPagina(1); setSel([]); });
  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const podeEtiquetar = can("canais.pedidos.etiquetar");
  const gerar = useMutation({
    mutationFn: (ids: string[]) => api.call(api.client.POST("/canais/pedidos/etiquetas", { body: { pedido_ids: ids, formato, reimprimir } })),
    onSuccess: (r) => {
      setResultado(r);
      setSel([]);
      qc.invalidateQueries({ queryKey: ["canais", "etiquetas"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  const marcaTodos = itens.length > 0 && itens.every((p) => sel.includes(p.id));
  const aoSelecionar = (ids: string[]) => setSel(ids.slice(0, MAX_LOTE));
  const acoesLote = (
    <>
      {podeEtiquetar && (
        <>
          <Select value={formato} onChange={(e) => setFormato(e.target.value as "pdf" | "zpl")} aria-label="Formato da etiqueta" options={[{ value: "pdf", label: "PDF (impressora comum)" }, { value: "zpl", label: "ZPL (impressora térmica)" }]} data-testid="etiquetas-formato" />
          <label className="cv-sw"><input type="checkbox" checked={reimprimir} onChange={(e) => setReimprimir(e.target.checked)} data-testid="etiquetas-reimprimir" />Reimprimir</label>
          <Button className="sm primary" carregando={gerar.isPending} onClick={() => gerar.mutate(sel)} data-testid="etiquetas-gerar"><Printer className="ic" />Gerar etiquetas</Button>
        </>
      )}
      <Button className="sm" onClick={() => setSepararIds(sel)} data-testid="etiquetas-separacao"><ClipboardText className="ic" />Lista de separação</Button>
    </>
  );
  return (
    <CanaisPagina titulo="Etiquetas e separação" perm="canais.pedidos.ver">
      <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />
      <div className="cv-barra">
        <div className="seg cv-seg" role="group" aria-label="Situação da etiqueta">
          {FILTROS.map((f) => <button key={f.v} aria-pressed={filtro === f.v} onClick={() => setFiltro(f.v)} data-testid={`etiquetas-filtro-${f.v || "todos"}`}>{f.t}</button>)}
        </div>
      </div>
      <div className="cv-barra">
        <label className="cv-busca"><MagnifyingGlass className="ic" aria-hidden /><ComMicrofone aoTexto={setTexto}><input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Nº do pedido, do pacote, do envio ou comprador" aria-label="Buscar pedidos" data-testid="etiquetas-busca" /></ComMicrofone></label>
        {(contas.data?.length ?? 0) > 1 && <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todos os canais e contas" options={(contas.data ?? []).map((c) => ({ value: c.id, label: `${NOME_CANAL[c.canal] ?? c.canal} · ${c.apelido}` }))} aria-label="Canal e conta" />}
        <label className="cv-data"><span>De</span><Input type="date" value={de} max={ate || undefined} onChange={(e) => setDe(e.target.value)} aria-label="Pedidos a partir de" data-testid="etiquetas-de" /></label>
        <label className="cv-data"><span>Até</span><Input type="date" value={ate} min={de || undefined} onChange={(e) => setAte(e.target.value)} aria-label="Pedidos até" data-testid="etiquetas-ate" /></label>
      </div>
      {lista.isLoading ? <Spinner /> : lista.isError ? <Empty title="Não foi possível carregar os pedidos" text="Tente novamente em instantes." /> : itens.length === 0 ? (
        <Empty icon={<Truck />} title={filtro || q || de || ate ? "Nenhum pedido com esse filtro" : "Nenhum pedido com envio ainda"} text={filtro || q || de || ate ? "Altere o filtro, o período ou a busca." : "Os pedidos pagos com envio pelo canal aparecem aqui para imprimir a etiqueta."} />
      ) : (
        <>
          <TabelaResponsiva rotulo="Etiquetas e separação"
            className="table-wrap"
            reiniciar={`${filtro}${q}${conta}${de}${ate}${pagina}`}
            lote={{ quantidade: sel.length, acoes: acoesLote, limpar: () => setSel([]) }}
            colunas={[
              { id: "sel", label: "Seleção", prioridade: 1, papel: "selecao" },
              { id: "pedido", label: "Pedido no canal", prioridade: 1 },
              { id: "envio", label: "Envio", prioridade: 3 },
              { id: "comprador", label: "Comprador", prioridade: 2 },
              { id: "itens", label: "Itens", prioridade: 2 },
              { id: "data", label: "Pedido em", prioridade: 3 },
              { id: "etiqueta", label: "Etiqueta", prioridade: 1 },
            ]}
          >
            <table data-testid="etiquetas-lista">
              <thead>
                <tr>
                  <th style={{ width: 36 }}><input type="checkbox" aria-label="Selecionar todos os pedidos desta página" checked={marcaTodos} onChange={(e) => aoSelecionar(e.target.checked ? itens.map((p) => p.id) : [])} /></th>
                  <th>Pedido no canal</th><th>Envio</th><th>Comprador</th><th>Itens</th><th>Pedido em</th><th>Etiqueta</th>
                </tr>
              </thead>
              <tbody>
                {itens.map((p: PedidoEtq) => {
                  const e = ESTADO[p.etiqueta];
                  return (
                    <tr key={p.id} data-testid="etiqueta-linha" data-ext={p.ext_pedido_id} data-etiqueta={p.etiqueta}>
                      <td><input type="checkbox" aria-label={`Selecionar o pedido ${p.ext_pedido_id}`} checked={sel.includes(p.id)} onChange={(ev) => aoSelecionar(ev.target.checked ? [...sel, p.id] : sel.filter((x) => x !== p.id))} /></td>
                      <td><div className="cv-cel"><MarcaCanal canal={p.canal} pequena /><div><span className="mono">{p.ext_pedido_id}</span><small>{p.conta_apelido}</small></div></div></td>
                      <td className="mono">{p.ext_envio_id}</td>
                      <td>{p.comprador}</td>
                      <td className="num">{p.qtd_itens} un<small className="cv-sub">{p.itens} {p.itens === 1 ? "item" : "itens"}</small></td>
                      <td>{diaHoraBR(p.criado_no_canal_em)}</td>
                      <td><Selo tom={e.tom}>{e.texto}</Selo>{p.etiqueta_erro && <small className="cv-aviso-txt">{p.etiqueta_erro}</small>}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginas pagina={pagina} total={total} aoMudar={setPagina} />
        </>
      )}
      {sel.length > 0 && modo !== "celular" && (
        <div className="cv-bulk" role="toolbar" aria-label="Ações em lote" data-testid="etiquetas-barra-lote">
          <span><b>{sel.length}</b> {sel.length === 1 ? "selecionado" : "selecionados"}</span>
          {acoesLote}
          <button className="btn ghost sm" onClick={() => setSel([])}>Limpar</button>
        </div>
      )}
      <ResultadoEtiquetas r={resultado} formato={formato} onRepetir={(ids) => { setResultado(null); gerar.mutate(ids); }} onFechar={() => setResultado(null)} />
      <ListaSeparacaoModal ids={separar} onFechar={() => setSepararIds(null)} />
    </CanaisPagina>
  );
}
