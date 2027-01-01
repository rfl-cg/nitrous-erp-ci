// Notas de compra no celular (CEL-15A, moldes de lista e folha): a lista por dia, a busca, as situações em pílulas e, ao tocar
// numa nota, a folha com os dados e as ações. Consultas, ações e permissões são as da tela do computador (`../NotasCompras`).
import { Check, DotsThreeVertical, DownloadSimple, EnvelopeSimple, Eye, FileArchive, FileCode, MagnifyingGlass, Plus, Printer, Receipt, ShoppingBag, X } from "@phosphor-icons/react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, contagem, formatDoc } from "../../../lib/format";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar } from "../../../ui/ErroCarregar";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { Button, useToast } from "../../../ui/ui";
import { dataBRd, periodoDoMes, Selo, SITUACAO_COMPRA, VazioPeriodo, type Periodo } from "../comum";
import { ResultadoImportacao } from "../ImportarXML";
import { ConsultaAutomatica, JanelasDeCompra, useNotasCompras, type NotaCompra } from "../NotasCompras";
import "./fiscal-celular.css";

const TOM: Record<string, Tom> = { verde: "sucesso", amarelo: "aviso", vermelho: "perigo", azul: "info" };
const TIPO = { nfe: "NF-e", nfse: "NFS-e" } as const;
const validas = (l: (AcaoDaFolha | false)[]) => l.filter((x): x is AcaoDaFolha => !!x);

export default function NotasComprasCelular() {
  const c = useNotasCompras();
  const { pacote, can, periodo, setPeriodo, q, setQ, sit, setSit, tipo, enviando, res, lista, itens, input, importar, entradaEmail, setImportarNFSe, setEntradaXML, consultarSEFAZ, nav } = c;
  const [folha, setFolha] = useEstadoDaTela<"" | "mais" | "importar">("compras-fiscal-cel:folha", "");
  const [filtrando, setFiltrando] = useEstadoDaTela("compras-fiscal-cel:filtrando", false);
  const [aberta, setAberta] = useEstadoDaTela<string | null>("compras-fiscal-cel:aberta", null);
  const importa = can("fiscal.compras.importar");
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));
  const nota = itens.find((n) => n.id === aberta);

  const linha = (n: NotaCompra) => {
    const s = SITUACAO_COMPRA[n.situacao];
    return (
      <Linha
        testid="linha-nota-compra"
        titulo={n.fornecedor_nome}
        secundaria={
          <>
            <span className="fis-cel-l">{`nº ${n.numero} · ${TIPO[n.tipo]}`}</span>
            {n.compra_numero ? <span className="fis-cel-l">Compra nº {n.compra_numero}</span> : n.conta_pagar_numero ? <span className="fis-cel-l">Conta a pagar nº {n.conta_pagar_numero}</span> : null}
            {n.manifestacao && !n.manifestacao_enviada && <span className="pill-t">não enviada</span>}
            <span className="fis-cel-l"><SeloAssinaturaXML verificacao={n.verificacao_xml} nfse={n.tipo === "nfse"} /></span>
          </>
        }
        valor={brl(n.valor_total)}
        situacao={s ? { texto: s.nome, tom: TOM[s.cor] ?? "neutro" } : undefined}
        aoTocar={() => setAberta(n.id)}
        abreDialogo
      />
    );
  };

  const importacoes: (AcaoDaFolha | false)[] = [
    { rotulo: "NF-e de produtos", icone: FileCode, aoTocar: () => input.current?.click() },
    { rotulo: "NFS-e de serviços", icone: FileCode, testid: "importar-nfse-compras", aoTocar: () => setImportarNFSe(true) },
    !!entradaEmail.data?.ativo && { rotulo: "Receber por e-mail", icone: EnvelopeSimple, testid: "entrada-xml-compras", aoTocar: () => setEntradaXML(true) },
  ];
  const mais: (AcaoDaFolha | false)[] = [
    importa && { rotulo: "Consultar notas na SEFAZ", icone: MagnifyingGlass, desabilitada: enviando, aoTocar: () => void consultarSEFAZ() },
    pacote.pode && { rotulo: "Pacote do contador", icone: FileArchive, testid: "abrir-pacote-contador", aoTocar: pacote.abrir },
    can("estoque.compras.ver") && { rotulo: "Compras de produtos", icone: ShoppingBag, aoTocar: () => void nav({ to: "/estoque/compras-produtos" }) },
  ];

  return (
    <div className="fis-cel fis-cel-lista">
      <Tela
        nome="notas-compras"
        testid="notas-compras-celular"
        topo={<Topo titulo="Notas de compras" subtitulo={periodo.rotulo} aoTocarSubtitulo={() => setFiltrando(true)} acoes={validas(mais).length ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") }] : undefined} />}
      >
        {!semRede && <BuscaCelular rotulo="Buscar nota de compra" valor={q} aoMudar={setQ} aoFiltrar={() => setFiltrando(true)} filtrosAtivos={tipo ? 1 : 0} />}
        {!semRede && (
          <div className="fis-cel-pilulas">
            <Pilulas rotulo="Situação" opcoes={[{ valor: "", rotulo: "Todas" }, ...Object.entries(SITUACAO_COMPRA).map(([valor, s]) => ({ valor, rotulo: s.nome }))]} valor={sit} aoEscolher={(v) => setSit(v === sit ? "" : v)} />
          </div>
        )}
        {importa && (
          <>
            <Button type="button" className="cel-bt primary alto" disabled={enviando} onClick={() => setFolha("importar")} data-testid="importar-compras">
              <Plus aria-hidden="true" />
              Importar XML
            </Button>
            <input ref={input} type="file" accept=".xml,text/xml,application/xml" multiple hidden onChange={(e) => void importar(e.target.files)} data-testid="arquivos-compras" />
          </>
        )}
        <ConsultaAutomatica c={c} />
        {res && <ResultadoImportacao r={res} />}
        {semRede ? (
          <>
            <SemConexao detalhe="A lista de notas de compra aparece quando a conexão voltar." />
            <Button type="button" className="cel-bt alto" onClick={() => void lista.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            <AvisoAtualizar q={lista} />
            {itens.length > 0 && <TotalDaLista rotulo={`Total de ${contagem(lista.data?.total ?? 0, "nota", "notas")}`} valor={brl(lista.data?.soma)} />}
            <ListaCelular
              consulta={lista}
              oque="as notas de compra"
              rotulo="Notas de compras"
              itens={itens}
              chave={(n) => n.id}
              linha={linha}
              grupos={porData((n: NotaCompra) => n.emissao.slice(0, 10))}
              paginacao={lista}
              vazio={<VazioPeriodo periodo={periodo} ultimoEm={null} oque="registro de nota de compra" artigo="o" onVer={setPeriodo} icon={<ShoppingBag className="ic" />} />}
            />
          </>
        )}
        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={validas(mais)} />
        <FolhaDeAcoes aberta={folha === "importar"} titulo="Importar XML" onFechar={() => setFolha((x) => (x === "importar" ? "" : x))} acoes={validas(importacoes)} />
        <Folha aberta={!!nota} titulo={nota ? `Nota nº ${nota.numero}` : ""} onFechar={() => setAberta(null)}>
          {nota && <DaNota c={c} n={nota} fechar={() => setAberta(null)} />}
        </Folha>
        {filtrando && <Filtros c={c} onFechar={() => setFiltrando(false)} />}
      </Tela>
      <JanelasDeCompra c={c} />
    </div>
  );
}

/** Os dados e as ações de uma nota de compra. */
function DaNota({ c, n, fechar }: { c: ReturnType<typeof useNotasCompras>; n: NotaCompra; fechar: () => void }) {
  const { custoOculto, can, podeImprimir, baixar, baixarXML, gerarCompra, descartar, escolherManifestacao, podeManifestar, podeGerarCompra, setVerNFSe, nav } = c;
  // a folha sai antes de a ação abrir outra janela ou mudar de tela
  const faz = (acao: () => unknown) => () => (fechar(), void acao());
  const s = SITUACAO_COMPRA[n.situacao];
  const acoes: (AcaoDaFolha | false)[] = [
    !!n.compra_id && { rotulo: "Ver compra", icone: Eye, aoTocar: () => void nav({ to: "/estoque/compras-produtos/$id/editar", params: { id: n.compra_id! } }) },
    podeGerarCompra(n) && { rotulo: "Gerar compra", icone: ShoppingBag, testid: "gerar-compra", aoTocar: () => void gerarCompra(n) },
    !n.compra_id && !!n.conta_pagar_id && { rotulo: `Ver conta a pagar nº ${n.conta_pagar_numero}`, icone: Receipt, testid: "conta-pagar-nota", aoTocar: () => void nav({ to: "/financeiro/contas-a-pagar/$id", params: { id: n.conta_pagar_id! } }) },
    n.tipo === "nfse" && { rotulo: "Retenções e conta a pagar", icone: Receipt, testid: "ver-nfse-recebida", aoTocar: () => setVerNFSe(n.id) },
    !custoOculto && podeImprimir && n.tipo === "nfe" && { rotulo: "Imprimir DANFE", icone: Printer, aoTocar: () => void baixar(`/fiscal/notas-compras/${n.id}/danfe/pdf`, { falha: "Não foi possível imprimir o DANFE." }) },
    !custoOculto && { rotulo: "Baixar XML", icone: DownloadSimple, aoTocar: () => void baixarXML(n) },
    podeManifestar(n) && { rotulo: "Manifestar", icone: Check, testid: "manifestar", aoTocar: () => escolherManifestacao(n) },
    can("fiscal.compras.excluir") && { rotulo: "Descartar", icone: X, perigo: true, aoTocar: () => void descartar(n) },
  ];
  return (
    <div className="fis-cel-item">
      <dl className="kv-l">
        <dt>Fornecedor</dt>
        <dd>{n.fornecedor_nome}</dd>
        <dt>CPF/CNPJ</dt>
        <dd>{formatDoc(n.fornecedor_documento)}</dd>
        <dt>Emissão</dt>
        <dd>{dataBRd(n.emissao)}</dd>
        <dt>Valor total</dt>
        <dd className="num">{brl(n.valor_total)}</dd>
        <dt>Tipo</dt>
        <dd>{TIPO[n.tipo]}</dd>
        <dt>Situação</dt>
        <dd>
          {s && <Selo s={s} />}
          {n.manifestacao && !n.manifestacao_enviada && <span className="pill-t">não enviada</span>}
        </dd>
        <dt>Chave de acesso</dt>
        <dd className="mono fis-cel-chave">{n.chave || "—"}</dd>
      </dl>
      <SeloAssinaturaXML verificacao={n.verificacao_xml} motivo nfse={n.tipo === "nfse"} />
      <ul className="cel-acoes">
        {validas(acoes).map(({ rotulo, icone: Icone, testid, perigo, aoTocar }) => (
          <li key={rotulo}>
            <button type="button" className={perigo ? "perigo" : undefined} data-testid={testid} onClick={faz(aoTocar)}>
              {Icone && <Icone aria-hidden="true" />}
              <span>{rotulo}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Período e tipo de documento. */
function Filtros({ c, onFechar }: { c: ReturnType<typeof useNotasCompras>; onFechar: () => void }) {
  const toast = useToast();
  const [rascunho, setRascunho] = useEstadoDaTela<{ periodo: Periodo; tipo: string } | null>("compras-fiscal-cel:rascunho", null);
  const r = rascunho ?? { periodo: c.periodo, tipo: c.tipo };
  const escolhido = usePeriodoDaFolha(r.periodo, (periodo) => setRascunho({ ...r, periodo }), "fis-cel");
  const fechar = () => (setRascunho(null), onFechar());
  return (
    <FolhaDeFiltros
      aberta
      onFechar={fechar}
      onLimpar={() => {
        const mes = periodoDoMes();
        escolhido.limpar(mes);
        setRascunho({ periodo: mes, tipo: "" });
      }}
      onAplicar={() => {
        const datas = escolhido.digitado();
        if (datas === null) return void toast(PERIODO_INCOMPLETO, "erro");
        c.setPeriodo(datas ?? r.periodo);
        c.setTipo(r.tipo);
        fechar();
      }}
    >
      <div className="fis-cel-filtros">
        {escolhido.bloco}
        <div className="fis-cel-grupo">
          <span className="fis-cel-rotulo">Tipo</span>
          <Pilulas rotulo="Tipo" opcoes={[{ valor: "", rotulo: "Todas" }, { valor: "nfe", rotulo: "NF-e" }, { valor: "nfse", rotulo: "NFS-e" }]} valor={r.tipo} aoEscolher={(tipo) => setRascunho({ ...r, tipo })} />
        </div>
      </div>
    </FolhaDeFiltros>
  );
}
