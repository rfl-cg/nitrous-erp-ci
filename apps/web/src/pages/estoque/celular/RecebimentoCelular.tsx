// Recebimento de mercadoria pela câmera no celular (CEL-11, desenhos receber.webp e confere.webp).
// Carregado sob demanda somente ao tocar em «Receber mercadoria» no celular; reutiliza a câmera (`useCamera` + `VisorDaCamera`),
// o casamento de códigos/embalagens (`casarLinhaCompra` / `casarCodigo`), o sinal de leitura (`sinalDeLeitura`) e as regras de
// `useRecebimentoCompra` sem duplicação.
import {
  Barcode,
  Camera,
  Check,
  DotsThreeVertical,
  Flashlight,
  NotePencil,
  Package,
  SpeakerHigh,
  SpeakerSlash,
  Trash,
  X,
} from "@phosphor-icons/react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { gravar, ler } from "../../../lib/armazenamento";
import { arred, parseNum, qtd, virgula } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { sinalDeLeitura } from "../../../lib/sinal-leitura";
import { AprovacaoCaixa } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { VisorDaCamera } from "../../../ui/celular/VisorDaCamera";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { historicoAssentado, useLayer } from "../../../ui/layers";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, useConfirm, useToast } from "../../../ui/ui";
import { Stepper } from "../../campo/Stepper";
import { useCamera, type FaseCamera } from "../../campo/useCamera";
import { CamposLote } from "../loteComum";
import {
  useRecebimentoCompra,
  type CandidatoLeitura,
  type ErroEnvioRecebimento,
  type LinhaRecebimento,
} from "../recebimentoRegras";
import "../../../ui/celular/celular.css";
import "../../../ui/celular/leitor.css";
import "../../../ui/celular/visor-da-camera.css";
import "./recebimento-celular.css";

const PREF_SOM = "nitrous:leitor-som";
const lerSom = () => {
  const v = ler("local", PREF_SOM);
  return v === null ? true : v === "1";
};

const TITULOS_CAMERA: Partial<Record<FaseCamera, string>> = {
  negada: "Câmera bloqueada",
  inseguro: "Conexão segura necessária",
  "sem-camera": "Nenhuma câmera encontrada",
  erro: "Não foi possível iniciar a leitura",
};

const AVISOS_CAMERA: Partial<Record<FaseCamera, string>> = {
  negada: "Permita o uso da câmera nas permissões do navegador ou digite o código abaixo.",
  inseguro: "Acesse o sistema pelo endereço https ou digite o código abaixo.",
  "sem-camera": "Digite o código abaixo ou use um leitor Bluetooth.",
  erro: "Tente novamente ou digite o código abaixo.",
};

type Props = {
  compraId: string;
  open: boolean;
  onClose: () => void;
};

type LinhaConferencia = {
  ordem: number;
  nome: string;
  unidade: string;
  foto?: string | null;
  esperadoLabel: "Pedido" | "Pendente";
  esperado: number;
  contado: number;
  diferenca: number;
  situacao: "ok" | "falta" | "sobra";
  avaria: string;
};

/** Camada da etapa 2: o «voltar» do aparelho desce de Conferir para Contar sem perder nada. */
function CamadaEtapa({ ativa, aoVoltar }: { ativa: boolean; aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayer(ativa, ref, aoVoltar, false, true);
  return <span ref={ref} hidden />;
}

export default function RecebimentoCelular({ compraId, open, onClose }: Props) {
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const r = useRecebimentoCompra(compraId, open, onClose, { salvarRascunho: true });

  const [etapa, setEtapa] = useState<"contar" | "conferir">("contar");
  const [som, setSom] = useState<boolean>(lerSom);
  const [feedback, setFeedback] = useState("");
  const [feedbackTipo, setFeedbackTipo] = useState<"ok" | "erro" | "">("");
  const [maisAberta, setMaisAberta] = useState(false);
  const [nfeFolhaAberta, setNfeFolhaAberta] = useState(false);
  const [nfeSecaoAberta, setNfeSecaoAberta] = useState(false);
  const [ambiguo, setAmbiguo] = useState<{ codigo: string; candidatos: CandidatoLeitura[] } | null>(null);
  const [lotesAbertos, setLotesAbertos] = useState<Record<number, boolean>>({});
  const [avariaOrdem, setAvariaOrdem] = useState<number>(0);
  const [visivel, setVisivel] = useState<boolean>(() => (typeof document === "undefined" ? true : !document.hidden));

  const camadaRef = useRef<HTMLDivElement>(null);
  const campoCodigoRef = useRef<HTMLInputElement>(null);
  const campoNfeRef = useRef<HTMLInputElement>(null);
  const campoObsRef = useRef<HTMLInputElement>(null);
  const fotoInputRef = useRef<HTMLInputElement>(null);
  const qtdRefs = useRef<Record<number, HTMLInputElement | null>>({});
  const pausadoRef = useRef(false);

  const idCodigo = useId();
  const idAvariaItem = useId();
  const idAvariaTexto = useId();
  const idNfe = useId();
  const idObs = useId();
  const idNfeFolha = useId();
  const idObsFolha = useId();

  // Ao trocar de compra: reinicia etapa e avisos locais
  useEffect(() => {
    setEtapa("contar");
    setFeedback("");
    setFeedbackTipo("");
    setMaisAberta(false);
    setNfeFolhaAberta(false);
    setNfeSecaoAberta(false);
    setAmbiguo(null);
    setLotesAbertos({});
    setAvariaOrdem(0);
  }, [compraId]);

  // Para a câmera imediatamente quando o aplicativo vai para segundo plano ou a tela bloqueia.
  useEffect(() => {
    const aoMudarVisibilidade = () => {
      setVisivel(!document.hidden);
    };
    document.addEventListener("visibilitychange", aoMudarVisibilidade);
    return () => {
      document.removeEventListener("visibilitychange", aoMudarVisibilidade);
    };
  }, []);

  // Volta a rolagem ao topo quando muda de etapa ou conclui.
  useEffect(() => {
    camadaRef.current?.scrollTo(0, 0);
  }, [etapa, r.feito]);

  const podeReceber = Boolean(r.info.data?.pode_receber);
  const cameraAtiva =
    open &&
    visivel &&
    podeReceber &&
    etapa === "contar" &&
    r.feito === null &&
    !maisAberta &&
    !nfeFolhaAberta &&
    !ambiguo;
  pausadoRef.current = !cameraAtiva || r.enviando;

  const processarLeitura = (bruto: string, origem: "camera" | "digitado") => {
    const res = r.lerCodigo(bruto, { semToast: true });
    if (res.tipo === "vazio") return;
    if (res.ok) {
      sinalDeLeitura("ok", som);
      const sufixoEmb = res.embalagem ? ` (${res.embalagem.sigla})` : "";
      setFeedback(`${res.linha.nome}${sufixoEmb}: +${qtd(res.delta)} ${res.linha.unidade}`.trim());
      setFeedbackTipo("ok");
      return;
    }
    if (res.tipo === "ambiguo") {
      sinalDeLeitura("ok", som);
      setAmbiguo({ codigo: res.codigo, candidatos: res.candidatos });
      return;
    }
    if (res.tipo === "invalido") {
      if (origem === "digitado") sinalDeLeitura("erro", som);
      setFeedback(`Leitura incerta (${res.codigo}). Aproxime a câmera e tente novamente.`);
      setFeedbackTipo("erro");
      return;
    }
    sinalDeLeitura("erro", som);
    if (res.tipo === "ja_recebido") {
      setFeedback(`${res.linha.nome} já foi totalmente recebido nesta compra.`);
    } else {
      setFeedback(`O código ${res.codigo} não está entre os itens a receber desta compra.`);
    }
    setFeedbackTipo("erro");
  };

  const cam = useCamera(cameraAtiva, (valor) => processarLeitura(valor, "camera"), pausadoRef, { repetirApos: 2000 });

  // Camada raiz sobre a página da compra: voltar fecha folha → etapa Conferir → etapa Contar (perguntando se há dados).
  const fecharDireto = () => r.fechar(true);
  useLayer(open, camadaRef, fecharDireto, true, true);
  const perguntaSaida = useFecharComPergunta(open && r.sujo && etapa === "contar" && r.feito === null, fecharDireto);

  const pedirVoltarRaiz = () => {
    if (r.feito !== null || !r.sujo) {
      fecharDireto();
      return;
    }
    perguntaSaida.pedir();
  };

  const voltarParaContar = () => {
    if (r.cega) r.setConferido(null);
    setEtapa("contar");
  };

  const focarErro = (detalhe?: ErroEnvioRecebimento) => {
    if (!detalhe) return;
    if (detalhe.ordem !== undefined) {
      const ord = detalhe.ordem;
      if (detalhe.campo === "lote" || detalhe.campo === "validade" || detalhe.campo === "fabricacao") {
        setLotesAbertos((m) => ({ ...m, [ord]: true }));
      }
      if (etapa !== "contar") {
        if (r.cega) r.setConferido(null);
        setEtapa("contar");
      }
      requestAnimationFrame(() => {
        if (detalhe.campo === "quantidade") {
          const input = qtdRefs.current[ord];
          input?.scrollIntoView({ block: "center" });
          input?.focus();
          return;
        }
        const li = camadaRef.current?.querySelector<HTMLElement>(`[data-rec-ordem="${ord}"]`);
        li?.scrollIntoView({ block: "center" });
        const campoInvalid = li?.querySelector<HTMLElement>('[aria-invalid="true"], .has-error input, input');
        campoInvalid?.focus();
      });
      return;
    }
    if (detalhe.campo === "nfe_numero") {
      setNfeSecaoAberta(true);
      requestAnimationFrame(() => {
        campoNfeRef.current?.scrollIntoView({ block: "center" });
        campoNfeRef.current?.focus();
      });
    } else if (detalhe.campo === "observacao") {
      setNfeSecaoAberta(true);
      requestAnimationFrame(() => {
        campoObsRef.current?.scrollIntoView({ block: "center" });
        campoObsRef.current?.focus();
      });
    }
  };

  const focarPrimeiroItem = () => {
    const primeiro = r.linhas.find((l) => l.recebivel);
    if (!primeiro) return;
    const input = qtdRefs.current[primeiro.ordem];
    input?.scrollIntoView({ block: "center" });
    input?.focus();
  };

  const confirmarContagemCega = async () => {
    const res = await r.confirmarContagem();
    if (res.ok) {
      setEtapa("conferir");
    } else {
      focarErro(res.erro);
    }
  };

  const irParaConferirNormal = () => {
    if (r.escolhidos.length === 0) {
      focarPrimeiroItem();
      return;
    }
    setEtapa("conferir");
  };

  const registrar = async (restante: boolean) => {
    const res = await r.enviar(restante);
    if (res.ok) {
      sinalDeLeitura("ok", som);
      return;
    }
    if (!res.cancelado && res.erro) {
      focarErro(res.erro);
    }
  };

  const confirmarReceberRestante = async () => {
    await historicoAssentado();
    const ok = await confirm(
      "Receber todo o saldo pendente?",
      "Todos os itens ainda pendentes desta compra darão entrada no estoque.",
      "Receber restante",
      false,
      "Cancelar",
      true,
    );
    if (!ok) return;
    await registrar(true);
  };

  const confirmarLimpar = async () => {
    await historicoAssentado();
    const ok = await confirm(
      "Limpar contagem em andamento?",
      "As quantidades, lotes e avarias digitados serão excluídos.",
      "Limpar contagem",
      true,
      "Cancelar",
      true,
    );
    if (!ok) return;
    r.limparEstado(true);
    setFeedback("");
    setFeedbackTipo("");
    setEtapa("contar");
  };

  const alternarSom = () => {
    setSom((atual) => {
      const novo = !atual;
      gravar("local", PREF_SOM, novo ? "1" : "0");
      return novo;
    });
  };

  const incrementar = (l: LinhaRecebimento, delta: number) => {
    const atual = parseNum(r.qtds[l.ordem] ?? "") || 0;
    const prox = Math.max(0, arred(atual + delta, 3));
    r.alterarQtd(l.ordem, prox === 0 ? "" : virgula(String(prox)));
  };

  // Totais do rodapé da etapa Contar (nunca calcula nem exibe pedido no modo cego).
  const resumoRodape = useMemo(() => {
    const totalDigitado = r.linhas.reduce((s, l) => s + (parseNum(r.qtds[l.ordem] ?? "") || 0), 0);
    if (r.cega) {
      const totalContadoTexto = qtd(arred(totalDigitado, 3));
      return { rotulo: "Itens contados", valor: totalContadoTexto };
    }
    const totalPedido = r.linhas.reduce((s, l) => s + parseNum(l.pedido), 0);
    const totalConferido = r.linhas.reduce((s, l) => s + parseNum(l.recebido) + (parseNum(r.qtds[l.ordem] ?? "") || 0), 0);
    return { rotulo: "Itens conferidos", valor: `${qtd(arred(totalConferido, 3))} de ${qtd(arred(totalPedido, 3))}` };
  }, [r.cega, r.linhas, r.qtds]);

  // Linhas da etapa Conferir (divergentes vs sem divergência).
  const conferenciaLinhas = useMemo<LinhaConferencia[]>(() => {
    if (r.cega && r.conferido) {
      return r.conferido.linhas.map((d) => ({
        ordem: d.ordem,
        nome: d.nome,
        unidade: d.unidade,
        foto: r.fotoDaLinha.get(d.ordem),
        esperadoLabel: "Pendente",
        esperado: parseNum(d.pendente),
        contado: parseNum(d.contado),
        diferenca: parseNum(d.diferenca),
        situacao: d.situacao,
        avaria: d.avaria,
      }));
    }
    return r.linhas
      .filter((l) => l.recebivel)
      .map((l) => {
        const contado = parseNum(r.qtds[l.ordem] ?? "") || 0;
        const pendente = parseNum(l.pendente);
        const dif = arred(contado - pendente, 3);
        const situacao: "ok" | "falta" | "sobra" = dif < 0 ? "falta" : dif > 0 ? "sobra" : "ok";
        return {
          ordem: l.ordem,
          nome: l.nome,
          unidade: l.unidade,
          foto: l.foto_id,
          esperadoLabel: parseNum(l.recebido) > 0 ? "Pendente" : "Pedido",
          esperado: pendente,
          contado,
          diferenca: dif,
          situacao,
          avaria: r.avarias[l.ordem]?.trim() ?? "",
        };
      });
  }, [r.cega, r.conferido, r.fotoDaLinha, r.linhas, r.qtds, r.avarias]);

  const divergentes = useMemo(
    () => conferenciaLinhas.filter((d) => d.situacao !== "ok" || d.avaria !== ""),
    [conferenciaLinhas],
  );
  const semDivergencia = useMemo(
    () => conferenciaLinhas.filter((d) => d.situacao === "ok" && d.avaria === ""),
    [conferenciaLinhas],
  );
  const unidadesFaltantes = useMemo(
    () => arred(conferenciaLinhas.reduce((s, d) => s + (d.diferenca < 0 ? Math.abs(d.diferenca) : 0), 0), 3),
    [conferenciaLinhas],
  );

  const recebiveis = useMemo(() => r.linhas.filter((l) => l.recebivel), [r.linhas]);
  const ordemAvariaAtiva = useMemo(() => {
    if (recebiveis.some((l) => l.ordem === avariaOrdem)) return avariaOrdem;
    const comDif = divergentes.find((d) => recebiveis.some((l) => l.ordem === d.ordem));
    return comDif?.ordem ?? recebiveis[0]?.ordem ?? 0;
  }, [avariaOrdem, divergentes, recebiveis]);

  const ultimoLinha = useMemo(
    () => (r.ultimoLido !== null ? r.linhas.find((l) => l.ordem === r.ultimoLido && l.recebivel) ?? null : null),
    [r.linhas, r.ultimoLido],
  );

  const semRede = !r.info.data && (r.info.isPaused || (r.info.isError && ehErroDeRede(r.info.error)));
  const numeroCompra = r.info.data?.numero;
  const fornecedorNome = r.info.data?.fornecedor_nome ?? "";

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: som ? "Desativar som da leitura" : "Ativar som da leitura", icone: som ? SpeakerSlash : SpeakerHigh, aoTocar: alternarSom },
    { rotulo: "Nota fiscal e observação", icone: NotePencil, aoTocar: () => setNfeFolhaAberta(true) },
    ...(!r.cega && podeReceber ? [{ rotulo: "Receber o restante", icone: Package, aoTocar: () => void confirmarReceberRestante() }] : []),
    ...(r.sujo ? [{ rotulo: "Limpar contagem", icone: Trash, perigo: true, aoTocar: () => void confirmarLimpar() }] : []),
  ];

  const acoesTopoContar: [AcaoTopo?, AcaoTopo?] = [
    cam.lanterna !== null && !cam.semCamera
      ? {
          rotulo: cam.lanterna ? "Desativar lanterna" : "Ativar lanterna",
          icone: Flashlight,
          aoTocar: () => void cam.alternarLanterna().then((ok) => !ok && toast("Não foi possível acender a lanterna", "erro")),
        }
      : undefined,
    podeReceber && r.feito === null
      ? { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberta(true), abre: "dialog" }
      : undefined,
  ];

  const renderTopo = () => {
    if (r.feito !== null) {
      return (
        <Topo
          titulo={`Recebimento nº\u00a0${r.feito.codigo} registrado`}
          subtitulo={`Compra nº\u00a0${r.feito.compra_numero} · ${r.feito.fornecedor_nome}`}
          aoVoltar={fecharDireto}
        />
      );
    }
    if (etapa === "conferir" && r.info.data) {
      return (
        <Topo
          titulo="Conferência de recebimento"
          subtitulo={`Compra nº\u00a0${r.info.data.numero} · ${fornecedorNome}`}
          aoVoltar={voltarParaContar}
        />
      );
    }
    return (
      <Topo
        titulo={numeroCompra !== undefined ? `Recebimento da compra nº\u00a0${numeroCompra}` : "Recebimento de mercadoria"}
        subtitulo={fornecedorNome || undefined}
        aoVoltar={pedirVoltarRaiz}
        acoes={acoesTopoContar}
      />
    );
  };

  const renderRodape = () => {
    if (r.feito !== null) {
      return (
        <RodapeTarefa
          acao={{ id: "recebimento-fechar", testid: "recebimento-fechar", rotulo: "Fechar", aoTocar: fecharDireto }}
        />
      );
    }
    if (!podeReceber) return undefined;
    if (etapa === "conferir") {
      const bloqueado = r.cega && (!r.conferido || !r.conferido.pode_lancar);
      return (
        <RodapeTarefa
          secundaria={{
            rotulo: r.cega ? "Recontar" : "Voltar",
            testid: r.cega ? "recontar" : "voltar-contagem",
            aoTocar: voltarParaContar,
          }}
          acao={{
            id: r.cega ? "lancar-contagem" : "confirmar-recebimento",
            testid: r.cega ? "lancar-contagem" : "confirmar-recebimento",
            rotulo: "Registrar entrada",
            icone: Check,
            aoTocar: () => registrar(false),
            carregando: r.enviando,
            rotuloCarregando: "Registrando…",
            desabilitado: bloqueado,
          }}
        />
      );
    }
    if (r.cega) {
      return (
        <RodapeTarefa
          resumo={resumoRodape}
          acao={{
            id: "confirmar-contagem",
            testid: "confirmar-contagem",
            rotulo: "Confirmar contagem",
            icone: Check,
            aoTocar: confirmarContagemCega,
            carregando: r.enviando,
            rotuloCarregando: "Conferindo…",
            falta: r.contados.length === 0 ? { texto: "Conte ao menos um item", ir: focarPrimeiroItem } : null,
          }}
        />
      );
    }
    return (
      <RodapeTarefa
        resumo={resumoRodape}
        acao={{
          id: "conferir-itens",
          testid: "conferir-itens",
          rotulo: "Conferir itens",
          aoTocar: irParaConferirNormal,
          falta: r.escolhidos.length === 0 ? { texto: "Informe ao menos um item", ir: focarPrimeiroItem } : null,
        }}
      />
    );
  };

  return createPortal(
    <div
      ref={camadaRef}
      className="rec-sobre"
      role="dialog"
      aria-modal="true"
      aria-label={numeroCompra !== undefined ? `Receber mercadoria · compra nº ${numeroCompra}` : "Receber mercadoria"}
      tabIndex={-1}
      data-testid="recebimento-celular"
    >
      <span ref={perguntaSaida.ref} hidden />
      <CamadaEtapa ativa={open && etapa === "conferir" && r.feito === null} aoVoltar={voltarParaContar} />
      {r.gerenteNode}
      {confirmNode}
      {perguntaSaida.node}

      <div className="cel cel-tela">
        {renderTopo()}

        <div className="cel-corpo">
          {r.feito !== null ? (
            <div data-testid="recebimento-feito" className="rec-avaria-box">
              <section className="cel-cartao rec-cartao">
                <div className="rec-feito-topo">
                  <span className="rec-feito-ic" aria-hidden="true">
                    <Check />
                  </span>
                  <div>
                    <h2>Recebimento nº {r.feito.codigo} registrado</h2>
                    <p className="rec-mudo">O estoque registrou apenas o recebido; eventual saldo restante continua pendente na compra.</p>
                  </div>
                </div>
                {r.fotosEnviadas > 0 && (
                  <p className="rec-feito-ok">
                    {r.fotosEnviadas === 1 ? "1 foto de avaria anexada à compra." : `${r.fotosEnviadas} fotos de avaria anexadas à compra.`}
                  </p>
                )}
                {r.erroFotos && (
                  <p className="rec-feito-aviso" role="alert">
                    Não foi possível anexar a foto da avaria: {r.erroFotos} Você pode anexá-la em Anexos da compra.
                  </p>
                )}
              </section>

              <Secao titulo={`Itens que entraram no estoque (${r.feito.itens.length})`}>
                <div className="cel-cartao">
                  {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                  <ul className="lp-lista" aria-label="Itens registrados no estoque">
                    {r.feito.itens.map((it) => {
                      const difEstoque = parseNum(it.qtd_estoque) !== parseNum(it.quantidade);
                      const qtdEstoqueTexto = qtd(it.qtd_estoque);
                      return (
                        <LinhaProduto
                          key={it.ordem}
                          foto={it.foto_id}
                          nome={it.nome}
                          secundaria={juntar(
                            it.codigo,
                            it.lote && `Lote ${it.lote}`,
                            it.validade && `Validade ${it.validade}`,
                          )}
                          colunas={[
                            { titulo: "Recebido", valor: comUnidade(qtd(it.quantidade), it.unidade) },
                            difEstoque && { titulo: "No estoque", valor: qtdEstoqueTexto },
                            it.qtd_esperada && it.qtd_esperada !== it.quantidade
                              ? { titulo: "Esperado", valor: comUnidade(qtd(it.qtd_esperada), it.unidade), tom: "mudo" }
                              : undefined,
                          ]}
                        >
                          {it.avaria && <small className="rec-div-nota rec-div-alerta">Avaria: {it.avaria}</small>}
                        </LinhaProduto>
                      );
                    })}
                  </ul>
                </div>
              </Secao>
            </div>
          ) : semRede ? (
            <>
              <SemConexao detalhe="Os itens da compra aparecem quando a conexão voltar." />
              <Button type="button" className="cel-bt alto" onClick={() => void r.info.refetch()}>
                Tentar novamente
              </Button>
            </>
          ) : r.info.isLoading ? (
            <EsqueletoLista />
          ) : estadoDaLista(r.info, false) === "erro" ? (
            <ErroCarregar q={r.info} oque="os itens da compra" />
          ) : !r.info.data ? null : !r.info.data.pode_receber ? (
            <section className="cel-cartao rec-cartao">
              <p className="rec-alerta" role="alert">
                {r.info.data.motivo}
              </p>
              <Button type="button" className="cel-bt alto" onClick={fecharDireto}>
                Voltar à compra
              </Button>
            </section>
          ) : etapa === "conferir" ? (
            <div data-testid="conferencia-resultado" className="rec-avaria-box">
              {divergentes.length > 0 && (
                <Secao titulo={`Itens com divergência (${divergentes.length})`}>
                  <div className="cel-cartao">
                    {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                    <ul className="lp-lista" aria-label="Itens com divergência">
                      {divergentes.map((d) => (
                        <LinhaProduto
                          key={d.ordem}
                          data-testid={`divergencia-${d.ordem}`}
                          data-situacao={d.situacao}
                          foto={d.foto}
                          nome={d.nome}
                          colunas={[
                            { titulo: d.esperadoLabel, valor: comUnidade(qtd(d.esperado), d.unidade) },
                            { titulo: r.cega ? "Contado" : "Recebido", valor: comUnidade(qtd(d.contado), d.unidade) },
                            {
                              titulo: "Divergência",
                              valor:
                                d.situacao === "ok"
                                  ? "Nenhuma"
                                  : `${d.situacao === "falta" ? "−" : "+"} ${comUnidade(qtd(Math.abs(d.diferenca)), d.unidade)}`,
                              tom: d.situacao === "ok" ? "ok" : "aviso",
                            },
                          ]}
                        >
                          <span className={`rec-div-nota ${d.situacao === "ok" ? "rec-div-ok" : "rec-div-alerta"}`} role={d.situacao === "ok" ? undefined : "alert"}>
                            {d.situacao === "ok" ? "Confere com o pedido" : d.situacao === "falta" ? "Continua pendente na compra" : "Excede o pedido"}
                          </span>
                          {d.avaria && <small className="rec-div-nota rec-div-alerta">Avaria: {d.avaria}</small>}
                        </LinhaProduto>
                      ))}
                    </ul>
                  </div>
                </Secao>
              )}

              {semDivergencia.length > 0 && (
                <Secao titulo={`Itens sem divergência (${semDivergencia.length})`}>
                  <div className="cel-cartao">
                    {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                    <ul className="lp-lista" aria-label="Itens sem divergência">
                      {semDivergencia.map((d) => (
                        <LinhaProduto
                          key={d.ordem}
                          data-testid={`divergencia-${d.ordem}`}
                          data-situacao={d.situacao}
                          foto={d.foto}
                          nome={d.nome}
                          colunas={[
                            { titulo: d.esperadoLabel, valor: comUnidade(qtd(d.esperado), d.unidade) },
                            { titulo: r.cega ? "Contado" : "Recebido", valor: comUnidade(qtd(d.contado), d.unidade) },
                            { titulo: "Divergência", valor: "Nenhuma", tom: "ok" },
                          ]}
                        />
                      ))}
                    </ul>
                  </div>
                </Secao>
              )}

              {r.cega && r.conferido && !r.conferido.pode_lancar && (
                <p className="rec-alerta" role="alert">
                  {r.conferido.motivo}
                </p>
              )}

              <AprovacaoCaixa tipo="compra" alvoId={compraId} />

              <section className="cel-cartao rec-cartao">
                <h3>Registro de avarias</h3>
                {recebiveis.length > 1 && (
                  <div className="rec-campo">
                    <label htmlFor={idAvariaItem}>Produto com avaria</label>
                    <select
                      id={idAvariaItem}
                      value={String(ordemAvariaAtiva)}
                      onChange={(e) => setAvariaOrdem(Number(e.target.value))}
                    >
                      {recebiveis.map((l) => (
                        <option key={l.ordem} value={String(l.ordem)}>
                          {l.nome}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                <div className="rec-campo">
                  <label htmlFor={idAvariaTexto}>Descrição da avaria</label>
                  <div className="rec-campo-com-foto">
                    <input
                      id={idAvariaTexto}
                      value={ordemAvariaAtiva ? (r.avarias[ordemAvariaAtiva] ?? "") : ""}
                      onChange={(e) => {
                        if (ordemAvariaAtiva) r.alterarAvaria(ordemAvariaAtiva, e.target.value);
                      }}
                      maxLength={200}
                      placeholder="Opcional: quantidade e foto"
                      data-testid="avaria-conferencia"
                    />
                    <button
                      type="button"
                      className="rec-bt-foto"
                      aria-label="Anexar foto de avaria"
                      onClick={() => fotoInputRef.current?.click()}
                      data-testid="anexar-foto-avaria"
                    >
                      <Camera aria-hidden="true" />
                    </button>
                    <input
                      ref={fotoInputRef}
                      type="file"
                      accept="image/*"
                      capture="environment"
                      multiple
                      hidden
                      aria-label="Foto de avaria"
                      data-testid="foto-avaria-input"
                      onChange={(e) => {
                        r.adicionarFotos(e.target.files);
                        e.target.value = "";
                      }}
                    />
                  </div>
                </div>
                {r.fotos.length > 0 && (
                  <ul className="rec-fotos" aria-label="Fotos de avaria anexadas" data-testid="lista-fotos-avaria">
                    {r.fotos.map((f) => (
                      <li key={f.id} className="rec-foto-item">
                        <img src={f.url} alt={f.nome} width={48} height={48} />
                        <span className="rec-foto-nome">{f.nome}</span>
                        <button
                          type="button"
                          className="rec-foto-rm"
                          aria-label={`Remover foto ${f.nome}`}
                          onClick={() => r.removerFoto(f.id)}
                        >
                          <X aria-hidden="true" />
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </section>

              {unidadesFaltantes > 0 && (
                <section className="cel-cartao rec-pendente-card" data-testid="saldo-pendente-card">
                  <div className="rec-pendente-texto">
                    <strong>Manter saldo pendente</strong>
                    <span>
                      Compra aberta com {qtd(unidadesFaltantes)} {unidadesFaltantes === 1 ? "unidade" : "unidades"}
                    </span>
                  </div>
                  <span className="rec-pendente-selo">Parcial</span>
                </section>
              )}

              <Recolhivel
                classe="rec-recolhivel"
                titulo="Nota fiscal e observação"
                sempreMontada
                aberta={nfeSecaoAberta || Boolean(r.nfe || r.obs || r.errosGerais.nfe_numero || r.errosGerais.observacao)}
                aoAlternar={setNfeSecaoAberta}
              >
                <div className="rec-avaria-box">
                  <div className="rec-campo">
                    <label htmlFor={idNfe}>Nota fiscal desta entrega</label>
                    <input
                      ref={campoNfeRef}
                      id={idNfe}
                      className={r.errosGerais.nfe_numero ? "invalid" : undefined}
                      aria-invalid={Boolean(r.errosGerais.nfe_numero) || undefined}
                      value={r.nfe}
                      onChange={(e) => r.setNfe(e.target.value)}
                      maxLength={20}
                      placeholder="Ex.: 12345"
                    />
                    {r.errosGerais.nfe_numero && (
                      <small className="rec-erro-campo" role="alert">
                        {r.errosGerais.nfe_numero}
                      </small>
                    )}
                  </div>
                  <div className="rec-campo">
                    <label htmlFor={idObs}>Observação</label>
                    <input
                      ref={campoObsRef}
                      id={idObs}
                      className={r.errosGerais.observacao ? "invalid" : undefined}
                      aria-invalid={Boolean(r.errosGerais.observacao) || undefined}
                      value={r.obs}
                      onChange={(e) => r.setObs(e.target.value)}
                      maxLength={300}
                      placeholder="Observação do recebimento (opcional)"
                    />
                    {r.errosGerais.observacao && (
                      <small className="rec-erro-campo" role="alert">
                        {r.errosGerais.observacao}
                      </small>
                    )}
                  </div>
                </div>
              </Recolhivel>

              {r.erro && (
                <p className="rec-alerta" role="alert">
                  {r.erro}
                </p>
              )}
            </div>
          ) : (
            <>
              {r.embalagensComErro.length > 0 && (
                <ErroApoio consultas={r.embalagensComErro.map((q) => [q, "as embalagens dos produtos"] as const)} />
              )}

              <div className="cel-leitor" data-testid="cel-leitor" data-fase={cam.fase}>
                <VisorDaCamera
                  cam={cam}
                  compacto
                  dica="Aponte a câmera para o código de barras"
                  testidVideo="cel-leitor-video"
                  testidSemCamera="cel-leitor-sem-camera"
                  testidLanterna="cel-leitor-lanterna"
                  titulos={TITULOS_CAMERA}
                  aviso={AVISOS_CAMERA[cam.fase] ?? ""}
                  rotuloTentar="Tentar novamente"
                />
                <p
                  className={`cel-leitor-resultado ${feedbackTipo === "ok" ? "rec-res-ok" : feedbackTipo === "erro" ? "rec-res-erro" : ""}`}
                  role="status"
                  aria-live="polite"
                  data-testid="rec-feedback"
                >
                  {feedback}
                </p>
                <form
                  className="cel-leitor-digitar"
                  onSubmit={(e) => {
                    e.preventDefault();
                    const v = r.codigo.trim();
                    if (!v) {
                      campoCodigoRef.current?.focus();
                      return;
                    }
                    processarLeitura(v, "digitado");
                  }}
                >
                  <label htmlFor={idCodigo}>
                    <Barcode aria-hidden="true" />
                    <input
                      ref={campoCodigoRef}
                      id={idCodigo}
                      value={r.codigo}
                      onChange={(e) => r.setCodigo(e.target.value)}
                      enterKeyHint="search"
                      autoComplete="off"
                      autoCapitalize="characters"
                      spellCheck={false}
                      aria-label="Código de barras lido"
                      placeholder="Digitar o código"
                      data-testid="leitor-codigo"
                    />
                  </label>
                  <Button type="submit" className="cel-bt">
                    Ler código
                  </Button>
                </form>
              </div>

              {r.cega ? (
                <p className="rec-nota" data-testid="rec-aviso-cega">
                  Conferência cega: conte a mercadoria e informe a quantidade de cada item (zero, se não recebido). O pedido só aparece após confirmar a contagem.
                </p>
              ) : (
                <p className="rec-nota">A quantidade é informada na unidade da compra; o recebimento não altera o financeiro.</p>
              )}

              {ultimoLinha && (
                <section className="cel-cartao" data-testid="rec-ultimo-lido">
                  <p className="rec-ultimo-titulo">Último lido</p>
                  {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                  <LinhaProduto
                    como="div"
                    foto={ultimoLinha.foto_id}
                    nome={ultimoLinha.nome}
                    colunas={
                      r.cega
                        ? undefined
                        : [{ titulo: "Pedido", valor: comUnidade(qtd(ultimoLinha.pedido), ultimoLinha.unidade) }]
                    }
                    controle={
                      <Stepper
                        nome={ultimoLinha.nome}
                        unidade={ultimoLinha.unidade}
                        valor={parseNum(r.qtds[ultimoLinha.ordem] ?? "") || 0}
                        onMenos={() => incrementar(ultimoLinha, -1)}
                        onMais={() => incrementar(ultimoLinha, 1)}
                        onDigitar={(n) => r.alterarQtd(ultimoLinha.ordem, n <= 0 ? "" : virgula(String(n)))}
                      />
                    }
                  />
                </section>
              )}

              <Secao titulo="Produtos da compra">
                <div className="cel-cartao">
                  {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                  <ul className="lp-lista" aria-label="Produtos da compra">
                    {r.linhas.map((l) => {
                      const digitado = parseNum(r.qtds[l.ordem] ?? "") || 0;
                      const errosLinha = r.errosPorOrdem[l.ordem];
                      const temErroLote = Boolean(errosLinha?.lote || errosLinha?.validade || errosLinha?.fabricacao);
                      const mostrarLote = l.controla_lote && l.recebivel && (digitado > 0 || lotesAbertos[l.ordem] || temErroLote);
                      const recebidoAtual = r.cega ? 0 : arred(parseNum(l.recebido) + digitado, 3);
                      const pendenteAtual = r.cega ? 0 : Math.max(0, arred(parseNum(l.pendente) - digitado, 3));

                      return (
                        <LinhaProduto
                          key={l.ordem}
                          data-rec-ordem={l.ordem}
                          foto={l.foto_id}
                          nome={l.nome}
                          secundaria={
                            r.cega
                              ? juntar(l.codigo, l.unidade)
                              : juntar(
                                  l.codigo,
                                  parseNum(l.maximo) > parseNum(l.pendente) &&
                                    `aceita até ${qtd(l.maximo)} (tolerância de ${qtd(r.info.data?.tolerancia_pct ?? "0")} %)`,
                                  parseNum(l.recebido_a_mais) > 0 && `recebido a mais: +${qtd(l.recebido_a_mais)}`,
                                )
                          }
                          colunas={
                            r.cega
                              ? undefined
                              : [
                                  { titulo: "Pedido", valor: comUnidade(qtd(l.pedido), l.unidade) },
                                  { titulo: "Recebido", valor: comUnidade(qtd(recebidoAtual), l.unidade) },
                                  {
                                    titulo: "Pendente",
                                    valor: comUnidade(qtd(pendenteAtual), l.unidade),
                                    tom: pendenteAtual === 0 ? "ok" : "aviso",
                                  },
                                ]
                          }
                        >
                          {l.recebivel ? (
                            <>
                              <div className="rec-ctrl">
                                <Stepper
                                  nome={l.nome}
                                  unidade={l.unidade}
                                  valor={digitado}
                                  campo={{
                                    rotulo: r.cega ? `Quantidade contada de ${l.nome}` : `Quantidade recebida de ${l.nome}`,
                                    texto: r.qtds[l.ordem] ?? "",
                                    aoDigitar: (v) => r.alterarQtd(l.ordem, v),
                                    testid: r.cega ? `contado-${l.ordem}` : `recebido-${l.ordem}`,
                                    invalido: Boolean(errosLinha?.quantidade),
                                    inputRef: (el) => {
                                      qtdRefs.current[l.ordem] = el;
                                    },
                                  }}
                                  onMenos={() => incrementar(l, -1)}
                                  onMais={() => incrementar(l, 1)}
                                />
                                {!r.cega && (
                                  <button
                                    type="button"
                                    className="btn ghost rec-bt-tudo"
                                    onClick={() => r.alterarQtd(l.ordem, l.pendente)}
                                    aria-label={`Receber tudo de ${l.nome}`}
                                  >
                                    Tudo
                                  </button>
                                )}
                              </div>
                              {errosLinha?.quantidade && (
                                <small className="rec-erro-campo" role="alert">
                                  {errosLinha.quantidade}
                                </small>
                              )}
                              {r.cega && (
                                <div className="rec-avaria-linha">
                                  <label htmlFor={`rec-avaria-${l.ordem}`}>Avaria (opcional)</label>
                                  <input
                                    id={`rec-avaria-${l.ordem}`}
                                    maxLength={200}
                                    value={r.avarias[l.ordem] ?? ""}
                                    placeholder="Avaria (opcional)"
                                    onChange={(e) => r.alterarAvaria(l.ordem, e.target.value)}
                                    aria-label={`Avaria de ${l.nome}`}
                                  />
                                </div>
                              )}
                              {l.controla_lote &&
                                (mostrarLote ? (
                                  <CamposLote
                                    nome={l.nome}
                                    valor={r.loteDe(l)}
                                    onChange={(v) => r.alterarLote(l.ordem, v)}
                                    erros={errosLinha}
                                  />
                                ) : (
                                  <button
                                    type="button"
                                    className="btn ghost rec-bt-lote"
                                    onClick={() => setLotesAbertos((m) => ({ ...m, [l.ordem]: true }))}
                                  >
                                    Lote e validade
                                  </button>
                                ))}
                            </>
                          ) : (
                            <span className="rec-mudo">Já recebido</span>
                          )}
                        </LinhaProduto>
                      );
                    })}
                  </ul>
                </div>
              </Secao>

              {r.erro && (
                <p className="rec-alerta" role="alert">
                  {r.erro}
                </p>
              )}
            </>
          )}
        </div>

        {renderRodape()}
      </div>

      <FolhaDeAcoes aberta={maisAberta} onFechar={() => setMaisAberta(false)} acoes={acoesMais} />

      <Folha
        aberta={nfeFolhaAberta}
        titulo="Nota fiscal e observação"
        onFechar={() => setNfeFolhaAberta(false)}
        rodape={
          <Button type="button" className="cel-bt primary alto largo" onClick={() => setNfeFolhaAberta(false)}>
            Concluir
          </Button>
        }
      >
        <div className="rec-avaria-box">
          <div className="rec-campo">
            <label htmlFor={idNfeFolha}>Nota fiscal desta entrega</label>
            <input
              id={idNfeFolha}
              value={r.nfe}
              onChange={(e) => r.setNfe(e.target.value)}
              maxLength={20}
              placeholder="Ex.: 12345"
            />
          </div>
          <div className="rec-campo">
            <label htmlFor={idObsFolha}>Observação</label>
            <input
              id={idObsFolha}
              value={r.obs}
              onChange={(e) => r.setObs(e.target.value)}
              maxLength={300}
              placeholder="Observação do recebimento (opcional)"
            />
          </div>
        </div>
      </Folha>

      <Folha
        aberta={ambiguo !== null}
        titulo="Selecionar produto"
        onFechar={() => setAmbiguo(null)}
        testid="rec-folha-ambiguo"
      >
        {ambiguo && (
          <div className="rec-avaria-box">
            <p className="rec-mudo">
              O código <span className="mono">{ambiguo.codigo}</span> corresponde a mais de um item desta compra. Selecione qual recebeu:
            </p>
            <ul className="rec-cand-lista">
              {ambiguo.candidatos.map((c) => (
                <li key={c.linha.ordem}>
                  <button
                    type="button"
                    className="rec-cand-bt"
                    onClick={() => {
                      const res = r.aplicarCandidato(c);
                      if (res.ok) {
                        sinalDeLeitura("ok", som);
                        setFeedback(`${res.linha.nome}: +${qtd(res.delta)} ${res.linha.unidade}`.trim());
                        setFeedbackTipo("ok");
                      }
                      setAmbiguo(null);
                    }}
                  >
                    <strong>{c.linha.nome}</strong>
                    <small>
                      Linha {c.linha.ordem}
                      {c.linha.codigo ? ` · ${c.linha.codigo}` : ""}
                      {c.embalagem ? ` · ${c.embalagem.sigla} (+${qtd(c.delta)})` : ""}
                    </small>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </Folha>
    </div>,
    document.body,
  );
}
