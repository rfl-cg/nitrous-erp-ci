// Lista de Notas de Serviços (NFS-e) no celular (CEL-15B, desenho `notas.webp` + `filtro.webp` + `selecao.webp`).
import { DotsThreeVertical, Export, FileArchive, FileCode, FileZip, GearSix, ListChecks, Plus, Printer, Receipt, ShieldCheck, Trash, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useEstadoDaTela, useReiniciarNaTela } from "../../../lib/estado-da-tela";
import { brl, contagem, digits } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { Button, Field, Input } from "../../../ui/ui";
import { periodoDoMes, VazioPeriodo, type Periodo } from "../comum";
import { ImportarNFSeModal } from "../ImportarNFSe";
import { usePacoteContador } from "../PacoteContadorEntrada";
import { STATUS_NFSE, type NotaServicoResumo } from "../nfse/comum";
import { SITUACOES_NFSE, useNotasServicoLista, type FiltrosAvancadosNfse } from "../nfse/nfseRegras";
import { EstadoSemConexao15B } from "./comum-15b";
import "./cel-15b.css";

const TOM_STATUS: Record<string, Tom> = {
  aberta: "neutro",
  enviando: "info",
  aprovada: "sucesso",
  reprovada: "aviso",
  cancelada: "perigo",
  denegada: "perigo",
};

function FolhaFiltrosNfse({
  aberta, periodo, f, onFechar, onAplicar, onLimpar,
}: {
  aberta: boolean;
  periodo: Periodo;
  f: FiltrosAvancadosNfse;
  onFechar: () => void;
  onAplicar: (p: Periodo, f: FiltrosAvancadosNfse) => void;
  onLimpar: () => void;
}) {
  // Sem rascunho (`null`), a folha mostra o filtro em vigor. Fechar descarta o rascunho, então ela reabre atualizada
  // (período mudado pelo estado vazio ou pelo endereço). Girar o aparelho não fecha: o rascunho continua.
  const [pRascunho, setPDraft] = useEstadoDaTela<Periodo | null>("nfse-lista:filtros-per", null);
  const [fRascunho, setFDraft] = useEstadoDaTela<FiltrosAvancadosNfse | null>("nfse-lista:filtros-av", null);
  const pDraft = pRascunho ?? periodo;
  const fDraft = fRascunho ?? f;
  const [erroPer, setErroPer] = useEstadoDaTela("nfse-lista:filtros-erro", "");
  const fechar = () => {
    setPDraft(null);
    setFDraft(null);
    setErroPer("");
    onFechar();
  };
  const per = usePeriodoDaFolha(pDraft, (novo) => { setPDraft(novo); setErroPer(""); }, "f15b");

  const aplicar = () => {
    const dig = per.digitado();
    if (dig === null) {
      setErroPer(PERIODO_INCOMPLETO);
      return;
    }
    onAplicar(dig ?? pDraft, fDraft);
    fechar();
  };
  const limpar = () => {
    const pad = periodoDoMes();
    setPDraft(pad);
    setFDraft({ rps: "", numero: "", nome: "", documento: "" });
    setErroPer("");
    per.limpar(pad);
    onLimpar();
    fechar();
  };

  return (
    <FolhaDeFiltros aberta={aberta} titulo="Filtrar NFS-e" onFechar={fechar} onLimpar={limpar} onAplicar={aplicar} rotuloAplicar="Aplicar filtros">
      <div className="f15b-folha f15b-form">
        {per.bloco}
        {erroPer && <p className="f15b-erro" role="alert">{erroPer}</p>}
        <div className="f15b-par">
          <Field label="RPS">
            <Input className="num" inputMode="numeric" value={fDraft.rps} onChange={(e) => setFDraft({ ...fDraft, rps: digits(e.target.value) })} aria-label="RPS" />
          </Field>
          <Field label="Número da NFS-e">
            <Input className="num" inputMode="numeric" value={fDraft.numero} onChange={(e) => setFDraft({ ...fDraft, numero: digits(e.target.value) })} aria-label="Número da NFS-e" />
          </Field>
        </div>
        <Field label="Razão social ou nome">
          <Input value={fDraft.nome} onChange={(e) => setFDraft({ ...fDraft, nome: e.target.value })} aria-label="Razão social ou nome" />
        </Field>
        <Field label="CPF ou CNPJ">
          <Input value={fDraft.documento} onChange={(e) => setFDraft({ ...fDraft, documento: e.target.value })} aria-label="CPF ou CNPJ" />
        </Field>
      </div>
    </FolhaDeFiltros>
  );
}

export default function NfseListaCelular() {
  const s = useNotasServicoLista();
  const pacote = usePacoteContador();
  const selecao = useSelecao("nfse-lista:selecao");
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("nfse-lista:filtros-abertos", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("nfse-lista:mais", false);
  const [loteAberto, setLoteAberto] = useEstadoDaTela("nfse-lista:lote-mais", false);
  useReiniciarNaTela("nfse-lista:limpar-sel", JSON.stringify(s.query), selecao.sair);

  const idsCarregados = s.itens.map((r) => r.id);
  const idsSel = [...selecao.marcados];
  const quantos = idsSel.length;
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));

  const novoBtn = s.can("fiscal.nfse.criar") ? (
    <Link to="/fiscal/nfse/novo" className="btn primary cel-bt" data-testid="nova-nfse">
      <Plus className="ic" />
      Nova NFS-e
    </Link>
  ) : null;

  const acoesMais: AcaoDaFolha[] = [
    ...(s.can("fiscal.nfse.criar") ? [{ rotulo: "Nova NFS-e", icone: Plus, aoTocar: () => void s.nav({ to: "/fiscal/nfse/novo" }) }] : []),
    ...(s.itens.length > 0 ? [{ rotulo: "Selecionar notas", icone: ListChecks, aoTocar: () => selecao.entrar() }] : []),
    ...(s.can("fiscal.nfse.criar") ? [{ rotulo: "Importar XMLs", icone: FileCode, aoTocar: () => s.setImportar(true) }] : []),
    ...(s.can("fiscal.nfse.exportar") ? [{ rotulo: s.exportando ? "Exportando…" : "Exportar planilha", icone: Export, aoTocar: () => void s.exportar() }] : []),
    ...(s.can("fiscal.pacote_contador") ? [{ rotulo: "Pacote do contador", icone: FileArchive, aoTocar: () => pacote.abrir() }] : []),
    { rotulo: "Atividades de serviço", icone: Receipt, aoTocar: () => void s.nav({ to: "/fiscal/nfse/atividades" }) },
    { rotulo: "Configurações da NFS-e", icone: GearSix, aoTocar: () => void s.nav({ to: "/fiscal/nfse/configuracoes" }) },
    { rotulo: "Certificado digital", icone: ShieldCheck, aoTocar: () => void s.nav({ to: "/fiscal/auxiliares", search: { aba: "certificado" } as never }) },
  ];

  const acoesLote: AcaoDaFolha[] = [
    ...(s.can("fiscal.nfse.emitir") ? [{ rotulo: "Emitir selecionadas", icone: Receipt, aoTocar: () => void s.emitirSelecionadas(idsSel, selecao.sair) }] : []),
    ...(s.podeImp ? [{ rotulo: "Imprimir selecionadas", icone: Printer, aoTocar: () => s.imprimirSelecionadas(idsSel) }] : []),
    ...(s.can("fiscal.nfse.exportar") ? [{ rotulo: "Exportar XMLs", icone: FileZip, aoTocar: () => s.exportarXMLs(idsSel) }] : []),
    ...(s.can("fiscal.nfse.excluir") ? [{ rotulo: `Excluir ${contagem(quantos, "selecionada", "selecionadas")}`, icone: Trash, perigo: true, aoTocar: () => void s.acoes.excluir(idsSel).then((ok) => { if (ok) selecao.sair(); }) }] : []),
  ];

  const acaoPrincipalLote = () => {
    if (s.can("fiscal.nfse.emitir") && s.itens.some((r) => selecao.marcados.has(r.id) && r.editavel && !r.substitui_id)) {
      return { rotulo: `Emitir (${quantos})`, icone: Receipt, carregando: s.emLote, rotuloCarregando: "Emitindo…", aoTocar: () => s.emitirSelecionadas(idsSel, selecao.sair), testid: "emitir-selecionadas" };
    }
    if (s.podeImp) {
      return { rotulo: `Imprimir (${quantos})`, icone: Printer, carregando: s.baixando, rotuloCarregando: "Gerando…", aoTocar: () => s.imprimirSelecionadas(idsSel), testid: "imprimir-selecionadas" };
    }
    if (s.can("fiscal.nfse.exportar")) {
      return { rotulo: `Exportar XMLs (${quantos})`, icone: FileZip, carregando: s.baixando, rotuloCarregando: "Exportando…", aoTocar: () => s.exportarXMLs(idsSel), testid: "exportar-xmls-nfse" };
    }
    return { rotulo: "Ações do lote", aoTocar: () => setLoteAberto(true) };
  };

  const renderLinha = (r: NotaServicoResumo) => {
    const sitInfo = STATUS_NFSE[r.status] ?? { nome: r.status, cor: "cinza" };
    const secundaria = (
      <>
        <span>
          {r.numero_nfse ? `NFS-e nº ${r.numero_nfse}` : `RPS nº ${r.numero}`}
          {r.natureza_nome ? ` · ${r.natureza_nome}` : ""}
        </span>
        {(r.simulada || r.substitui_id || r.origem === "importada" || r.verificacao_xml) && (
          <span className="f15b-selos">
            {r.simulada && <span className="nfse-sim">simulada</span>}
            {r.substitui_id && <span className="pill-t">substituta</span>}
            {r.origem === "importada" && <span className="pill-t">importada</span>}
            <SeloAssinaturaXML verificacao={r.verificacao_xml} motivo nfse />
          </span>
        )}
      </>
    );
    return (
      <Linha
        titulo={r.tomador_nome || "Sem tomador identificado"}
        secundaria={secundaria}
        valor={brl(r.valor)}
        situacao={{ texto: sitInfo.nome, tom: TOM_STATUS[r.status] ?? "neutro" }}
        href={`/fiscal/nfse/${r.id}`}
        aoTocar={() => void s.nav({ to: "/fiscal/nfse/$id", params: { id: r.id } })}
        selecao={selecao.daLinha(r.id)}
        aoSegurar={() => selecao.entrar(r.id)}
        seta
        testid="linha-nfse"
      />
    );
  };

  return (
    <div className="f15b">
      <Tela
        nome="fiscal-nfse-lista"
        topo={
          selecao.ativa ? (
            <TopoSelecao
              titulo={contagem(quantos, "nota selecionada", "notas selecionadas")}
              aoFechar={selecao.sair}
              aoSelecionarTodos={() => selecao.alternarTodos(idsCarregados)}
              rotuloTodos={quantos === idsCarregados.length ? "Desmarcar todas" : "Selecionar todas"}
            />
          ) : (
            <Topo
              titulo="Notas de serviços (NFS-e)"
              subtitulo={s.periodo.rotulo}
              aoTocarSubtitulo={() => setFiltrosAbertos(true)}
              acoes={[
                { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true), abre: "dialog" },
              ]}
            />
          )
        }
        rodape={
          selecao.ativa && quantos > 0 ? (
            <RodapeTarefa acao={acaoPrincipalLote()}>
              <Button type="button" className="cel-topo-bt" aria-label="Mais ações do lote" onClick={() => setLoteAberto(true)}>
                <DotsThreeVertical aria-hidden="true" weight="bold" />
              </Button>
            </RodapeTarefa>
          ) : null
        }
      >
        <ErroApoio consultas={[[s.config, OQUE.configNFSe]]} />

        {s.config.data && s.pendencias.length > 0 && (
          <div className="f15b-aviso" data-testid="pendencias-nfse">
            <div className="f15b-aviso-topo">
              <Warning aria-hidden="true" />
              <span>A emissão da NFS-e ainda não está pronta nesta loja</span>
            </div>
            <ul>
              {s.pendencias.map((p) => <li key={p}>{p}</li>)}
            </ul>
            <div className="f15b-acoes">
              <Link to="/fiscal/nfse/configuracoes" className="btn cel-bt">
                Configurar a emissão
              </Link>
            </div>
          </div>
        )}

        {s.config.data?.emissor === "simulado" && (
          <div className="f15b-aviso" data-tom="info">
            <span>Emissor <b>simulado</b>: as notas não vão à Sefin Nacional e não têm validade fiscal.</span>
          </div>
        )}

        <BuscaCelular
          rotulo="Cliente, CPF/CNPJ, número ou descrição"
          valor={s.q}
          aoMudar={s.setQ}
          aoFiltrar={() => setFiltrosAbertos(true)}
          filtrosAtivos={s.filtrosAtivos}
        />

        <div className="f15b-pilulas">
          <Pilulas
            rotulo="Situação das NFS-e"
            valor={s.sit || "todas"}
            aoEscolher={(v) => s.setSit(v === "todas" ? "" : v)}
            opcoes={[
              { valor: "todas", rotulo: "Todas" },
              ...SITUACOES_NFSE.map((st) => ({ valor: st, rotulo: STATUS_NFSE[st].nome })),
            ]}
          />
        </div>

        {s.lista.data && s.lista.data.total > 0 && (
          <TotalDaLista
            rotulo={`Total de ${contagem(s.lista.data.total, "NFS-e", "NFS-e")}`}
            valor={brl(s.lista.data.soma)}
          />
        )}

        {semRede ? (
          <EstadoSemConexao15B aoTentar={() => void s.lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={s.lista}
            oque="as NFS-e"
            rotulo="Notas de serviços (NFS-e)"
            itens={s.itens}
            chave={(r) => r.id}
            grupos={porData<NotaServicoResumo>((r) => r.emissao.slice(0, 10), (r) => r.valor)}
            paginacao={s.lista}
            marca={(r) => selecao.daLinha(r.id)?.marcada}
            vazio={<VazioPeriodo periodo={s.periodo} ultimoEm={s.lista.data?.ultimo_em} oque="registro de NFS-e" artigo="o" onVer={s.setPeriodo} icon={<Receipt className="ic" />} acao={novoBtn} />}
            linha={renderLinha}
          />
        )}
      </Tela>

      {filtrosAbertos && (
        <FolhaFiltrosNfse
          aberta={filtrosAbertos}
          periodo={s.periodo}
          f={s.f}
          onFechar={() => setFiltrosAbertos(false)}
          onAplicar={(p, nf) => { s.setPeriodo(p); s.setF(nf); }}
          onLimpar={() => { s.setPeriodo(periodoDoMes()); s.setF({ rps: "", numero: "", nome: "", documento: "" }); }}
        />
      )}

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />
      <FolhaDeAcoes aberta={loteAberto} titulo="Ações do lote" onFechar={() => setLoteAberto(false)} acoes={acoesLote} />
      {pacote.janela}
      {s.acoes.node}
      {s.nodeExportacao}
      {s.nodeConfirmLote}
      <ImportarNFSeModal open={s.importar} onClose={() => s.setImportar(false)} sentido="emitida" onImportado={s.invalidarLista} />
    </div>
  );
}
