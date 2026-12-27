import { msgErroCampo, msgErroSimples } from "../../lib/erro";
import { guardarPreviaCompraXML, MSG_SEM_PREVIA } from "../estoque/compraXML";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import type { Schemas } from "@nitrous/api-client";
import { Check, DownloadSimple, EnvelopeSimple, Eye, FileCode, Plus, Printer, Receipt, ShoppingBag, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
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
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type NotaCompra = Schemas["NotaCompra"];

const MANIFESTACOES = [
  { value: "ciencia", label: "Ciência da operação", txt: "Você recebeu a nota e sabe da operação (ainda dá para confirmar depois)." },
  { value: "confirmacao", label: "Confirmação da operação", txt: "A mercadoria chegou e a operação aconteceu como na nota." },
  { value: "desconhecimento", label: "Desconhecimento da operação", txt: "Você não reconhece a operação: a nota não é para você." },
  { value: "nao_realizada", label: "Operação não realizada", txt: "A operação aconteceu de outra forma (por exemplo, recusa da mercadoria). Exige justificativa." },
];

export function NotasComprasLista() {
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
  const input = useRef<HTMLInputElement>(null);
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [tipo, setTipo] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [res, setRes] = useState<Importacao | null>(null);
  const [importarNFSe, setImportarNFSe] = useState(false);
  const [entradaXML, setEntradaXML] = useState(false);
  // sem o segredo no servidor a entrada por e-mail fica desligada: a opção nem aparece no menu (CON-10)
  // erro-silencioso: sem a consulta a opção só não aparece; a janela trata o erro das próprias consultas
  const entradaEmail = useQuery({ queryKey: ["fiscal-entrada-xml"], enabled: can("fiscal.compras.importar"), queryFn: () => api.call(api.client.GET("/fiscal/entrada-xml")) });
  const [verNFSe, setVerNFSe] = useState<string | null>(null);
  const [manifestar, setManifestar] = useState<NotaCompra | null>(null);
  const [tipoManif, setTipoManif] = useState("ciencia");
  const [justificativa, setJustificativa] = useState("");
  const query = { q: busca || undefined, situacao: (sit || undefined) as "recebida" | undefined, tipo: (tipo || undefined) as "nfe" | undefined, de: periodo.de || undefined, ate: periodo.ate || undefined };
  const lista = useListaPaginada(["fiscal-notas-compras", query], (page, per_page) => api.call(api.client.GET("/fiscal/notas-compras", { params: { query: { ...query, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  // erro-silencioso: só a linha informativa da consulta automática na SEFAZ; sem ela a lista segue inteira (com o erro próprio) e o importar também
  const auto = useQuery({ queryKey: ["fiscal-compras-consulta-auto"], queryFn: () => api.call(api.client.GET("/fiscal/notas-compras/consulta-automatica")), staleTime: 30_000 });
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-notas-compras"] });

  const importar = async (files: FileList | null) => {
    const arquivos = Array.from(files ?? []).filter((f) => /\.xml$/i.test(f.name));
    if (arquivos.length === 0) return toast("Escolha arquivos .xml.", "erro");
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
    if (!(await confirm("Descartar esta nota?", `A nota ${n.numero} sai da lista (a compra já gerada não muda).`, "Descartar", true))) return;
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
  const registrar = async () => {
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
  };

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
      {auto.data && (
        <p className="muted" data-testid="consulta-auto" style={{ margin: "0 0 10px", fontSize: 13 }}>
          {auto.data.bloqueio
            ? auto.data.bloqueio
            : !auto.data.ativa
              ? "Consulta automática desligada nesta loja (Fiscal › Impostos e certificado › Configurações)."
              : auto.data.ultima_em
              ? `Última consulta automática: ${dataHoraBR(auto.data.ultima_em)} — ${auto.data.resultado}`
              : auto.data.intervalo_min > 0
                ? `Consulta automática ligada (a cada ${auto.data.intervalo_min} min): ainda não rodou.`
                : "Consulta automática ligada nesta loja, mas desligada no servidor."}
        </p>
      )}
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar nota de compra" placeholder="Chave, número ou fornecedor"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/notas-compras", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (n) => ({ titulo: `Nota de compra nº ${n.numero} · ${n.fornecedor_nome}`, detalhe: dataBRd(n.emissao), colunas: [{ titulo: "Total", valor: brl(n.valor_total) }] }),
            // a nota de compra não tem tela própria: escolher deixa só ela na lista, com as ações da linha
            abrir: (n) => setQ(n.chave || String(n.numero)),
          }}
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
                        <b className="mono">{n.numero}</b>
                        <small className="mono" style={{ wordBreak: "break-all" }}>
                          {n.chave}
                        </small>
                      </div>
                      <SeloAssinaturaXML verificacao={n.verificacao_xml} motivo nfse={n.tipo === "nfse"} />
                    </td>
                    <td data-label="Data">{dataBRd(n.emissao)}</td>
                    <td data-label="Fornecedor">
                      <div className="cell-name">
                        <b>{n.fornecedor_nome}</b>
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
                        {can("fiscal.compras.editar") && n.tipo === "nfe" && !["confirmacao", "desconhecimento", "nao_realizada"].includes(n.manifestacao) && (
                          <button className="icon-btn" onClick={() => (setManifestar(n), setTipoManif(n.manifestacao === "ciencia" ? "confirmacao" : "ciencia"))} aria-label={`Manifestar a nota ${n.numero}`} title="Manifestar" data-testid="manifestar">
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
      <Modal
        open={!!manifestar}
        onClose={() => setManifestar(null)}
        title="Manifestação do destinatário"
        footer={
          <>
            <button className="btn ghost" onClick={() => setManifestar(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={registrar} data-testid="registrar-manifestacao">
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
      </Modal>
      {pacote.janela}
      {node}
      <EntradaXMLModal open={entradaXML} onClose={() => setEntradaXML(false)} onImportado={invalidar} />
      <NFSeRecebidaModal id={verNFSe} onClose={() => setVerNFSe(null)} onMudou={invalidar} />
      <ImportarNFSeModal open={importarNFSe} onClose={() => setImportarNFSe(false)} sentido="tomada" onImportado={invalidar} />
    </>
  );
}
