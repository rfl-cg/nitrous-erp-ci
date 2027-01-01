import { msgErroCampo, msgErroSimples } from "../../lib/erro";
import { guardarPreviaCompraXML, MSG_SEM_PREVIA } from "../estoque/compraXML";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import type { Schemas } from "@nitrous/api-client";
import { Check, DownloadSimple, EnvelopeSimple, Eye, FileCode, Plus, Printer, Receipt, ShoppingBag, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, useRef } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { useSaidaDaFolha } from "./folha";
import { brl, dataHoraBR, formatDoc, contagem } from "../../lib/format";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { CarregarMais } from "../../ui/ListaCartoes";
import { Field, Modal, Popover, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { usePacoteContador } from "./PacoteContadorEntrada";
import { ComprasTabs } from "../estoque/comum";
import { dataBRd, periodoDoMes, PeriodoPicker, Selo, SITUACAO_COMPRA, VazioPeriodo, type Periodo } from "./comum";
import { enviarXMLs, ResultadoImportacao, type Importacao } from "./ImportarXML";
import { ImportarNFSeModal } from "./ImportarNFSe";
import { useDebouncedValor } from "../../lib/debounce";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { EntradaXMLModal } from "./EntradaXML";
import { NFSeRecebidaModal } from "./NFSeRecebida";
import { useCustoOculto } from "../../lib/listas-apoio";
import { CampoBusca } from "../../ui/CampoBusca";
import { DestaqueNaLista } from "../../ui/Sugestao";

export type NotaCompra = Schemas["NotaCompra"];

const MANIFESTACOES = [
  { value: "ciencia", label: "Ciência da operação", txt: "Você recebeu a nota e tem ciência da operação (a confirmação pode ser feita depois)." },
  { value: "confirmacao", label: "Confirmação da operação", txt: "A mercadoria foi recebida e a operação ocorreu conforme a nota." },
  { value: "desconhecimento", label: "Desconhecimento da operação", txt: "Você não reconhece a operação: a nota não se destina à sua empresa." },
  { value: "nao_realizada", label: "Operação não realizada", txt: "A operação não ocorreu como descrita (por exemplo, recusa da mercadoria). Exige justificativa." },
];

const NotasComprasCelular = lazy(() => import("./celular/NotasComprasCelular"));

export function NotasComprasLista() {
  return <VistaPorModo celular={<NotasComprasCelular />} mesa={<NotasComprasMesa />} />;
}

/** O que a lista de notas de compra sabe e faz, igual no computador e no celular. */
export function useNotasCompras() {
  const pacote = usePacoteContador({ semMenu: true });
  const can = useCan();
  const custoOculto = useCustoOculto(); // custo-58: o XML e o DANFE mostram preços
  // o mesmo que imprimir uma nota fiscal (o servidor confere)
  const podeImprimir = usePodeImprimir()("fiscal.notas") && can("fiscal.notas.ver");
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const celular = useModoUI() === "celular";
  const input = useRef<HTMLInputElement>(null);
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("compras-fiscal:periodo", () => periodoDoMes());
  const [q, setQ] = useEstadoDaTela("compras-fiscal:q", "");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useEstadoDaTela("compras-fiscal:sit", "");
  const [tipo, setTipo] = useEstadoDaTela("compras-fiscal:tipo", "");
  const [enviando, setEnviando] = useEstadoDaTela("compras-fiscal:enviando", false);
  const [res, setRes] = useEstadoDaTela<Importacao | null>("compras-fiscal:resultado", null);
  const [importarNFSe, setImportarNFSe] = useEstadoDaTela("compras-fiscal:nfse", false);
  const [entradaXML, setEntradaXML] = useEstadoDaTela("compras-fiscal:email", false);
  // sem o segredo no servidor a entrada por e-mail fica desligada: a opção nem aparece no menu (CON-10)
  // erro-silencioso: sem a consulta a opção só não aparece; a janela trata o erro das próprias consultas
  const entradaEmail = useQuery({ queryKey: ["fiscal-entrada-xml"], enabled: can("fiscal.compras.importar"), queryFn: () => api.call(api.client.GET("/fiscal/entrada-xml")) });
  const [verNFSe, setVerNFSe] = useEstadoDaTela<string | null>("compras-fiscal:ver-nfse", null);
  const [manifestar, setManifestar] = useEstadoDaTela<NotaCompra | null>("compras-fiscal:manifestar", null);
  const [tipoManif, setTipoManif] = useEstadoDaTela("compras-fiscal:tipo-manif", "ciencia");
  const [justificativa, setJustificativa] = useEstadoDaTela("compras-fiscal:justificativa", "");
  const query = { q: busca || undefined, situacao: (sit || undefined) as "recebida" | undefined, tipo: (tipo || undefined) as "nfe" | undefined, de: periodo.de || undefined, ate: periodo.ate || undefined };
  const lista = useListaPaginada(["fiscal-notas-compras", query], (page, per_page) => api.call(api.client.GET("/fiscal/notas-compras", { params: { query: { ...query, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  // erro-silencioso: só a linha informativa da consulta automática na SEFAZ; sem ela a lista segue inteira (com o erro próprio) e o importar também
  const auto = useQuery({ queryKey: ["fiscal-compras-consulta-auto"], queryFn: () => api.call(api.client.GET("/fiscal/notas-compras/consulta-automatica")), staleTime: 30_000 });
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-notas-compras"] });

  const importar = async (files: FileList | null) => {
    const arquivos = Array.from(files ?? []).filter((f) => /\.xml$/i.test(f.name));
    if (arquivos.length === 0) return toast("Selecione arquivos .xml.", "erro");
    setEnviando(true);
    try {
      const r = await enviarXMLs("/fiscal/notas-compras/importar-xml", arquivos);
      setRes(r);
      invalidar();
      toast(`${contagem(r.importadas, "importada", "importadas")}${r.erros ? ` · ${r.erros} com erro` : ""}`, r.erros ? "erro" : undefined);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível importar."), "erro");
    } finally {
      setEnviando(false);
      if (input.current) input.current.value = "";
    }
  };
  const baixarXML = (n: NotaCompra) => baixar(`/fiscal/notas-compras/${n.id}/xml`, { falha: "Não foi possível baixar o XML." });
  const gerarCompra = async (n: NotaCompra) => {
    try {
      const { blob, nome } = await api.download(`/fiscal/notas-compras/${n.id}/xml`);
      const r = await api.upload<Schemas["CompraXML"]>("/compras/xml", blob, nome);
      if (!guardarPreviaCompraXML(r)) return toast(MSG_SEM_PREVIA, "erro");
      nav({ to: "/estoque/compras-produtos/nova" });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível ler o XML."), "erro");
    }
  };
  const descartar = async (n: NotaCompra) => {
    if (!(await confirm("Descartar esta nota?", `A nota ${n.numero} será removida da lista (a compra já gerada não é alterada).`, "Descartar", true, "Cancelar", celular))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/notas-compras/{id}", { params: { path: { id: n.id } } }));
      invalidar();
      toast("Nota descartada");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível descartar."), "erro");
    }
  };
  const consultarSEFAZ = async () => {
    setEnviando(true);
    try {
      const r = await api.call(api.client.POST("/fiscal/notas-compras/consultar-sefaz"));
      toast(`${contagem(r.documentos, "documento recebido", "documentos recebidos")}. ${r.mensagem}`);
      invalidar();
    } catch (e) { toast(msgErroSimples(e, "Não foi possível consultar."), "erro"); }
    finally { setEnviando(false); }
  };
  const { executar: registrar, ocupado: registrando } = useAcaoUnicaDaTela("compras-fiscal:manifestar", async () => {
    if (!manifestar) return;
    try {
      const r = await api.call(api.client.POST("/fiscal/notas-compras/{id}/manifestar", { params: { path: { id: manifestar.id } }, body: { tipo: tipoManif as "ciencia", justificativa } }));
      toast(`Manifestação enviada: ${SITUACAO_COMPRA[r.situacao]?.nome}`);
      setManifestar(null);
      setJustificativa("");
      invalidar();
    } catch (e) {
      toast(msgErroCampo(e, ["justificativa"], "Não foi possível registrar."), "erro");
    }
  });
  const escolherManifestacao = (n: NotaCompra) => (setManifestar(n), setTipoManif(n.manifestacao === "ciencia" ? "confirmacao" : "ciencia"));
  const podeManifestar = (n: NotaCompra) => can("fiscal.compras.editar") && n.tipo === "nfe" && !["confirmacao", "desconhecimento", "nao_realizada"].includes(n.manifestacao);
  const podeGerarCompra = (n: NotaCompra) => !n.compra_id && !custoOculto && can("estoque.compras.importar") && n.tipo === "nfe";

  return { pacote, can, custoOculto, podeImprimir, toast, baixar, baixando, nav, node, input, periodo, setPeriodo, q, setQ, busca, sit, setSit, tipo, setTipo, enviando, res, importarNFSe, setImportarNFSe, entradaXML, setEntradaXML, entradaEmail, verNFSe, setVerNFSe, manifestar, setManifestar, tipoManif, setTipoManif, justificativa, setJustificativa, query, lista, itens, auto, invalidar, importar, baixarXML, gerarCompra, descartar, consultarSEFAZ, registrar, registrando, escolherManifestacao, podeManifestar, podeGerarCompra };
}

export type NotasDeCompra = ReturnType<typeof useNotasCompras>;

function NotasComprasMesa() {
  const c = useNotasCompras();
  const { pacote, can, custoOculto, podeImprimir, baixar, baixando, input, periodo, setPeriodo, q, setQ, busca, sit, setSit, tipo, setTipo, enviando, res, setImportarNFSe, setEntradaXML, entradaEmail, setVerNFSe, lista, itens, importar, baixarXML, gerarCompra, descartar, consultarSEFAZ, escolherManifestacao, podeManifestar } = c;

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Compras</div>
          <h1>Notas de compras</h1>
        </div>
        <div className="actions">
 {can("fiscal.compras.importar") && <button className="btn" disabled={enviando} onClick={consultarSEFAZ}>Consultar notas na SEFAZ</button>}
          {can("fiscal.compras.importar") && (
            <>
              <Popover
                align="right"
                trigger={({ toggle, ref, open }) => (
                  <button ref={ref} className="btn primary" onClick={toggle} aria-expanded={open} disabled={enviando} data-testid="importar-compras">
                    <Plus className="ic" />
                    Importar XML
                  </button>
                )}
              >
                {(close) => (
                  <>
                    <button className="it" onClick={() => (close(), input.current?.click())}>
                      <FileCode className="ic" />
                      NF-e de produtos
                    </button>
                    <button className="it" onClick={() => (close(), setImportarNFSe(true))} data-testid="importar-nfse-compras">
                      <FileCode className="ic" />
                      NFS-e de serviços
                    </button>
                    {entradaEmail.data?.ativo && (
                      <button className="it" onClick={() => (close(), setEntradaXML(true))} data-testid="entrada-xml-compras">
                        <EnvelopeSimple className="ic" />
                        Receber por e-mail
                      </button>
                    )}
                  </>
                )}
              </Popover>
              <input ref={input} type="file" accept=".xml,text/xml,application/xml" multiple hidden onChange={(e) => importar(e.target.files)} data-testid="arquivos-compras" />
            </>
          )}
          {pacote.botao}
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
        </div>
      </div>
      <ComprasTabs />
      <ConsultaAutomatica c={c} />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar nota de compra" placeholder="Chave, número ou fornecedor"
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas as situações" options={Object.entries(SITUACAO_COMPRA).map(([value, s]) => ({ value, label: s.nome }))} aria-label="Situação" style={{ width: 190 }} />
        <Select value={tipo} onChange={(e) => setTipo(e.target.value)} placeholder="Todas" options={[{ value: "nfe", label: "NF-e" }, { value: "nfse", label: "NFS-e" }]} aria-label="Tipo" style={{ width: 130 }} />
      </div>
      {res && <ResultadoImportacao r={res} />}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as notas de compra"
        vazio={itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={null} oque="registro de nota de compra" artigo="o" onVer={setPeriodo} icon={<ShoppingBag className="ic" />} /> : null}
      >
        <>
          <div className="table-wrap reveal">
            <table aria-label="Notas de compras" className="cartoes-cel">
              <thead>
                <tr>
                  <th>Chave / Número</th>
                  <th>Data</th>
                  <th>Fornecedor</th>
                  <th>Compra</th>
                  <th>Tipo</th>
                  <th>Situação</th>
                  <th className="r">Valor total</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((n, k) => (
                  <tr key={n.id} style={{ ["--i" as string]: k }} data-testid="linha-nota-compra">
                    <td data-label="Chave / Número">
                      <div className="cell-name">
                        <b className="mono"><DestaqueNaLista texto={String(n.numero)} q={busca} /></b>
                        <small className="mono" style={{ wordBreak: "break-all" }}>
                          <DestaqueNaLista texto={n.chave ?? ""} q={busca} />
                        </small>
                      </div>
                      <SeloAssinaturaXML verificacao={n.verificacao_xml} motivo nfse={n.tipo === "nfse"} />
                    </td>
                    <td data-label="Data">{dataBRd(n.emissao)}</td>
                    <td data-label="Fornecedor">
                      <div className="cell-name">
                        <b><DestaqueNaLista texto={n.fornecedor_nome} q={busca} /></b>
                        <small>{formatDoc(n.fornecedor_documento)}</small>
                      </div>
                    </td>
                    <td data-label="Compra">
                      {n.compra_id ? (
                        <Link to="/estoque/compras-produtos/$id/editar" params={{ id: n.compra_id }} className="mono">
                          #{n.compra_numero}
                        </Link>
                      ) : n.conta_pagar_id ? (
                        <Link to="/financeiro/contas-a-pagar/$id" params={{ id: n.conta_pagar_id }} className="mono" title="Conta a pagar" data-testid="conta-pagar-nota">
                          Conta a pagar #{n.conta_pagar_numero}
                        </Link>
                      ) : (
                        <span className="muted">—</span>
                      )}
                    </td>
                    <td data-label="Tipo">
                      <span className="pill-t" style={{ marginLeft: 0 }}>
                        {n.tipo === "nfe" ? "NF-e" : "NFS-e"}
                      </span>
                    </td>
                    <td data-label="Situação">
                      <Selo s={SITUACAO_COMPRA[n.situacao]} />
                      {n.manifestacao && !n.manifestacao_enviada && (
                        <span className="pill-t" title="Registrada aqui; a SEFAZ ainda não confirmou o evento">
                          não enviada
                        </span>
                      )}
                    </td>
                    <td data-label="Valor total" className="r num">{brl(n.valor_total)}</td>
                    <td>
                      <div className="row-act">
                        {n.compra_id ? (
                          <Link to="/estoque/compras-produtos/$id/editar" params={{ id: n.compra_id }} className="icon-btn" aria-label={`Ver compra da nota ${n.numero}`} title="Ver compra">
                            <Eye className="ic" />
                          </Link>
                        ) : (
                          !custoOculto && can("estoque.compras.importar") && n.tipo === "nfe" && (
                            <button className="icon-btn" onClick={() => gerarCompra(n)} aria-label={`Gerar compra da nota ${n.numero}`} title="Gerar compra" data-testid="gerar-compra">
                              <ShoppingBag className="ic" />
                            </button>
                          )
                        )}
                        {n.tipo === "nfse" && (
                          <button className="icon-btn" onClick={() => setVerNFSe(n.id)} aria-label={`Ver a NFS-e ${n.numero} e lançar conta a pagar`} title="Retenções e conta a pagar" data-testid="ver-nfse-recebida">
                            <Receipt className="ic" />
                          </button>
                        )}
                        {!custoOculto && podeImprimir && n.tipo === "nfe" && (
                          <button className="icon-btn" onClick={() => baixar(`/fiscal/notas-compras/${n.id}/danfe/pdf`, { falha: "Não foi possível imprimir o DANFE." })} disabled={baixando} aria-label={`Imprimir o DANFE da nota ${n.numero}`} title="Imprimir DANFE">
                            <Printer className="ic" />
                          </button>
                        )}
                        {!custoOculto && (
                          <button className="icon-btn" onClick={() => baixarXML(n)} disabled={baixando} aria-label={`Baixar XML da nota ${n.numero}`} title="Baixar XML">
                            <DownloadSimple className="ic" />
                          </button>
                        )}
                        {podeManifestar(n) && (
                          <button className="icon-btn" onClick={() => escolherManifestacao(n)} aria-label={`Manifestar a nota ${n.numero}`} title="Manifestar" data-testid="manifestar">
                            <Check className="ic" />
                          </button>
                        )}
                        {can("fiscal.compras.excluir") && (
                          <button className="icon-btn" onClick={() => descartar(n)} aria-label={`Descartar a nota ${n.numero}`} title="Descartar">
                            <X className="ic" />
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="table-foot reveal">
            <span>
              Registros · <b>{lista.data?.total}</b> no total
            </span>
            <span>
              Soma <b className="num">{brl(lista.data?.soma)}</b>
            </span>
          </div>
          <CarregarMais lista={lista} />
        </>
      </CorpoDaLista>
      <JanelasDeCompra c={c} />
    </>
  );
}

/** A situação da consulta automática na SEFAZ desta loja. */
export function ConsultaAutomatica({ c }: { c: NotasDeCompra }) {
  const { auto } = c;
  return (
    <>
      {auto.data && (
        <p className="muted" data-testid="consulta-auto" style={{ margin: "0 0 10px", fontSize: 13 }}>
          {auto.data.bloqueio
            ? auto.data.bloqueio
            : !auto.data.ativa
              ? "Consulta automática desativada nesta loja (Fiscal › Impostos e certificado › Configurações)."
              : auto.data.ultima_em
              ? `Última consulta automática: ${dataHoraBR(auto.data.ultima_em)} — ${auto.data.resultado}`
              : auto.data.intervalo_min > 0
                ? `Consulta automática ativada (a cada ${auto.data.intervalo_min} min): ainda não executada.`
                : "Consulta automática ativada nesta loja, mas desativada no servidor."}
        </p>
      )}
    </>
  );
}

/** Manifestação, pacote do contador, confirmação e as janelas de entrada por e-mail e de NFS-e. */
export function JanelasDeCompra({ c }: { c: NotasDeCompra }) {
  const { pacote, node, manifestar, setManifestar, tipoManif, setTipoManif, justificativa, setJustificativa, registrar, registrando, entradaXML, setEntradaXML, invalidar, verNFSe, setVerNFSe, importarNFSe, setImportarNFSe } = c;
  const fecharManifestacao = () => (setManifestar(null), setJustificativa(""));
  const saida = useSaidaDaFolha(!!justificativa.trim(), fecharManifestacao);
  return (
    <>
      <Modal
        open={!!manifestar}
        onClose={saida.fechar}
        title="Manifestação do destinatário"
        footer={
          <>
            <button className="btn ghost" onClick={saida.fechar}>
              Cancelar
            </button>
            <button className="btn primary" onClick={() => void registrar()} disabled={registrando} data-testid="registrar-manifestacao">
              Registrar
            </button>
          </>
        }
      >
        <p className="muted" style={{ marginTop: 0 }}>
          Nota {manifestar?.numero} de {manifestar?.fornecedor_nome}. A manifestação será enviada à SEFAZ com o certificado da loja.
        </p>
        <div className="type-pick" style={{ gridTemplateColumns: "1fr", maxWidth: 560 }} role="radiogroup" aria-label="Manifestação" {...radiosTeclado()}>
          {MANIFESTACOES.filter((m) => !(manifestar?.manifestacao === "ciencia" && m.value === "ciencia")).map((m) => (
            <button key={m.value} type="button" role="radio" aria-checked={tipoManif === m.value} onClick={() => setTipoManif(m.value)}>
              <b>{m.label}</b>
              <small>{m.txt}</small>
            </button>
          ))}
        </div>
        {tipoManif === "nao_realizada" && (
          <Field label="Justificativa" req hint="De 15 a 255 caracteres">
            <textarea rows={3} style={{ width: "100%" }} value={justificativa} onChange={(e) => setJustificativa(e.target.value)} aria-label="Justificativa" />
          </Field>
        )}
        {saida.marca}
      </Modal>
      {saida.node}
      {pacote.janela}
      {node}
      <EntradaXMLModal open={entradaXML} onClose={() => setEntradaXML(false)} onImportado={invalidar} />
      <NFSeRecebidaModal id={verNFSe} onClose={() => setVerNFSe(null)} onMudou={invalidar} />
      <ImportarNFSeModal open={importarNFSe} onClose={() => setImportarNFSe(false)} sentido="tomada" onImportado={invalidar} />
    </>
  );
}
