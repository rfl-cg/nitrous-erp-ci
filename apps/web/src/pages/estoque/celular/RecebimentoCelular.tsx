// Recebimento de mercadoria pela câmera no celular (CEL-11, desenhos receber.webp e confere.webp).
// Carregado sob demanda somente ao tocar em «Receber mercadoria» no celular; reutiliza o molde `Leitor` (câmera + campo
// digitado), `casarLinhaCompra` / `casarCodigo`, `sinalDeLeitura` e `useRecebimentoCompra` sem duplicação.
import {
  Camera,
  Check,
  DotsThreeVertical,
  NotePencil,
  Package,
  SpeakerHigh,
  SpeakerSlash,
  Trash,
  X,
} from "@phosphor-icons/react";
import { useEffect, useId, useMemo, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { arred, parseNum, qtd, virgula } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { gravarSomLeitura, lerSomLeitura, sinalDeLeitura } from "../../../lib/sinal-leitura";
import { AprovacaoCaixa } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Leitor } from "../../../ui/celular/Leitor";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { historicoAssentado, useLayer } from "../../../ui/layers";
import { FotoProduto } from "../../../ui/FotoProduto";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, useConfirm } from "../../../ui/ui";
import { Stepper } from "../../campo/Stepper";
import { CamposLote } from "../loteComum";
import { marcarRecebimentoCelularAtivo } from "../recebimentoAtivo";
import {
  MSG_ENVIO_SEM_RESPOSTA,
  useRecebimentoCompra,
  type CandidatoLeitura,
  type ErroEnvioRecebimento,
  type ErrosGeraisRecebimento,
  type LinhaRecebimento,
} from "../recebimentoRegras";
import "../../../ui/celular/celular.css";
import "../../../ui/celular/leitor.css";
import "../../../ui/celular/visor-da-camera.css";
import "./recebimento-celular.css";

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
  recebidoAntes: number;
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

/** Formulário único de nota fiscal e observação (usado no recolhível de Conferir e na folha de Mais ações). */
function CamposNfeObs({
  nfe,
  obs,
  aoMudarNfe,
  aoMudarObs,
  erros,
  nfeRef,
  obsRef,
}: {
  nfe: string;
  obs: string;
  aoMudarNfe: (v: string) => void;
  aoMudarObs: (v: string) => void;
  erros: ErrosGeraisRecebimento;
  nfeRef?: RefObject<HTMLInputElement | null>;
  obsRef?: RefObject<HTMLInputElement | null>;
}) {
  const idNfe = useId();
  const idObs = useId();
  return (
    <div className="rec-avaria-box">
      <div className="rec-campo">
        <label htmlFor={idNfe}>Nota fiscal desta entrega</label>
        <input
          ref={nfeRef}
          id={idNfe}
          className={erros.nfe_numero ? "invalid" : undefined}
          aria-invalid={Boolean(erros.nfe_numero) || undefined}
          value={nfe}
          onChange={(e) => aoMudarNfe(e.target.value)}
          maxLength={20}
          autoComplete="off"
          placeholder="Ex.: 12345"
        />
        {erros.nfe_numero && (
          <small className="rec-erro-campo" role="alert">
            {erros.nfe_numero}
          </small>
        )}
      </div>
      <div className="rec-campo">
        <label htmlFor={idObs}>Observação</label>
        <input
          ref={obsRef}
          id={idObs}
          className={erros.observacao ? "invalid" : undefined}
          aria-invalid={Boolean(erros.observacao) || undefined}
          value={obs}
          onChange={(e) => aoMudarObs(e.target.value)}
          maxLength={300}
          autoComplete="off"
          placeholder="Observação do recebimento (opcional)"
        />
        {erros.observacao && (
          <small className="rec-erro-campo" role="alert">
            {erros.observacao}
          </small>
        )}
      </div>
    </div>
  );
}

export default function RecebimentoCelular({ compraId, open, onClose }: Props) {
  const { confirm, node: confirmNode } = useConfirm();
  const r = useRecebimentoCompra(compraId, open, onClose, { salvarRascunho: true, lerEmbalagens: true });

  const [som, setSom] = useState<boolean>(lerSomLeitura);
  const [feedback, setFeedback] = useState("");
  const [feedbackTipo, setFeedbackTipo] = useState<"ok" | "erro" | "">("");
  const [maisAberta, setMaisAberta] = useState(false);
  const [nfeFolhaAberta, setNfeFolhaAberta] = useState(false);
  const [nfeSecaoAberta, setNfeSecaoAberta] = useState(false);
  const [confirmando, setConfirmando] = useState(false);
  const [ambiguo, setAmbiguo] = useState<{ codigo: string; candidatos: CandidatoLeitura[] } | null>(null);
  const [lotesAbertos, setLotesAbertos] = useState<Record<number, boolean>>({});
  const [avariaOrdem, setAvariaOrdem] = useState<number>(0);
  const [visivel, setVisivel] = useState<boolean>(() => (typeof document === "undefined" ? true : !document.hidden));

  const camadaRef = useRef<HTMLDivElement>(null);
  const campoNfeRef = useRef<HTMLInputElement>(null);
  const campoObsRef = useRef<HTMLInputElement>(null);
  const fotoInputRef = useRef<HTMLInputElement>(null);
  const qtdRefs = useRef<Record<number, HTMLInputElement | null>>({});
  const pausadoRef = useRef(false);

  const idAvariaItem = useId();
  const idAvariaTexto = useId();

  // Mantém a vista de recebimento montada durante rotação para paisagem >= 768 px, preservando contagem, notas, fotos e etapa.
  useEffect(() => {
    marcarRecebimentoCelularAtivo(open);
    return () => {
      marcarRecebimentoCelularAtivo(false);
    };
  }, [open]);

  // Ao trocar de compra: reinicia avisos e folhas locais (etapa/rascunho vêm de `useRecebimentoCompra`).
  useEffect(() => {
    setFeedback("");
    setFeedbackTipo("");
    setMaisAberta(false);
    setNfeFolhaAberta(false);
    setNfeSecaoAberta(false);
    setConfirmando(false);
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
  }, [r.etapa, r.feito]);

  const podeReceber = Boolean(r.info.data?.pode_receber);
  // Se o rascunho recuperado estava em «Conferir» na conferência cega mas sem resultado de conferência, volta a «Contar».
  const etapaAtual = r.etapa === "conferir" && (!r.cega || r.conferido) ? "conferir" : "contar";

  const fecharDireto = () => {
    if (r.enviando) return;
    r.fechar(true);
  };
  useLayer(open, camadaRef, fecharDireto, true, true);
  const perguntaSaida = useFecharComPergunta(
    open && r.sujo && etapaAtual === "contar" && r.feito === null && !r.enviando,
    fecharDireto,
  );

  // Pausa/desliga a câmera atrás de folhas, confirmações, liberação de gerente, envio em curso ou aba oculta.
  const cameraAtiva =
    open &&
    visivel &&
    podeReceber &&
    etapaAtual === "contar" &&
    r.feito === null &&
    !r.enviando &&
    !maisAberta &&
    !nfeFolhaAberta &&
    !ambiguo &&
    !confirmando &&
    !perguntaSaida.aberta &&
    !r.gerenteAberto;
  pausadoRef.current = !cameraAtiva;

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

  const pedirVoltarRaiz = () => {
    if (r.enviando) return;
    if (r.feito !== null || !r.sujo) {
      fecharDireto();
      return;
    }
    perguntaSaida.pedir();
  };

  const voltarParaContar = () => {
    if (r.enviando) return;
    if (r.cega) r.setConferido(null);
    r.setEtapa("contar");
  };

  const focarErro = (detalhe?: ErroEnvioRecebimento) => {
    if (!detalhe) return;
    if (detalhe.ordem !== undefined) {
      const ord = detalhe.ordem;
      if (detalhe.campo === "lote" || detalhe.campo === "validade" || detalhe.campo === "fabricacao") {
        setLotesAbertos((m) => ({ ...m, [ord]: true }));
      }
      if (etapaAtual !== "contar") {
        if (r.cega) r.setConferido(null);
        r.setEtapa("contar");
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
        const campoInvalid =
          li?.querySelector<HTMLElement>('[aria-invalid="true"]') ??
          li?.querySelector<HTMLElement>(".has-error input") ??
          li?.querySelector<HTMLElement>("input");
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
      r.setEtapa("conferir");
    } else {
      focarErro(res.erro);
    }
  };

  const irParaConferirNormal = () => {
    if (r.escolhidos.length === 0 && !r.reenvio) {
      focarPrimeiroItem();
      return;
    }
    r.setEtapa("conferir");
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
    if (r.enviando) return;
    await historicoAssentado();
    setConfirmando(true);
    let ok = false;
    try {
      ok = await confirm(
        "Receber todo o saldo pendente?",
        "Todos os itens ainda pendentes desta compra darão entrada no estoque.",
        "Receber restante",
        false,
        "Cancelar",
        true,
      );
    } finally {
      setConfirmando(false);
    }
    if (!ok) return;
    await registrar(true);
  };

  const confirmarLimpar = async () => {
    if (r.enviando) return;
    await historicoAssentado();
    setConfirmando(true);
    let ok = false;
    try {
      ok = await confirm(
        "Limpar contagem em andamento?",
        "As quantidades, lotes e avarias digitados serão excluídos.",
        "Limpar contagem",
        true,
        "Cancelar",
        true,
      );
    } finally {
      setConfirmando(false);
    }
    if (!ok) return;
    r.limparEstado(true);
    setFeedback("");
    setFeedbackTipo("");
  };

  const alternarSom = () => {
    setSom((atual) => {
      const novo = !atual;
      gravarSomLeitura(novo);
      return novo;
    });
  };

  const incrementar = (l: LinhaRecebimento, delta: number) => {
    const atual = parseNum(r.qtds[l.ordem] ?? "") || 0;
    const prox = Math.max(0, arred(atual + delta, 3));
    r.alterarQtd(l.ordem, prox === 0 ? "" : virgula(String(prox)));
  };

  // Contador por PRODUTOS (não unidades, que podem misturar kg/un/cx); na conferência cega nunca revela o total esperado.
  const resumoRodape = useMemo(() => {
    if (r.cega) {
      return { rotulo: "Produtos contados", valor: String(r.contados.length) };
    }
    const conferidos = r.linhas.filter((l) => !l.recebivel || (parseNum(r.qtds[l.ordem] ?? "") || 0) > 0).length;
    return { rotulo: "Produtos conferidos", valor: `${conferidos} de ${r.linhas.length}` };
  }, [r.cega, r.contados.length, r.linhas, r.qtds]);

  // Linhas da etapa Conferir (divergentes por quantidade vs sem divergência, evitando o item trocar de seção ao digitar avaria).
  const conferenciaLinhas = useMemo<LinhaConferencia[]>(() => {
    const porOrdem = new Map(r.linhas.map((l) => [l.ordem, l]));
    if (r.cega && r.conferido) {
      return r.conferido.linhas.map((d) => ({
        ordem: d.ordem,
        nome: d.nome,
        unidade: d.unidade,
        foto: r.fotoDaLinha.get(d.ordem),
        esperadoLabel: "Pendente",
        esperado: parseNum(d.pendente),
        recebidoAntes: 0,
        contado: parseNum(d.contado),
        diferenca: parseNum(d.diferenca),
        situacao: d.situacao,
        avaria: r.avarias[d.ordem]?.trim() || d.avaria,
      }));
    }
    return r.linhas
      .filter((l) => l.recebivel)
      .map((l) => {
        const contado = parseNum(r.qtds[l.ordem] ?? "") || 0;
        const pendente = parseNum(l.pendente);
        const dif = arred(contado - pendente, 3);
        const situacao: "ok" | "falta" | "sobra" = dif < 0 ? "falta" : dif > 0 ? "sobra" : "ok";
        const linhaOriginal = porOrdem.get(l.ordem);
        const recebidoAntes = linhaOriginal ? parseNum(linhaOriginal.recebido) : 0;
        return {
          ordem: l.ordem,
          nome: l.nome,
          unidade: l.unidade,
          foto: l.foto_id,
          esperadoLabel: recebidoAntes > 0 ? "Pendente" : "Pedido",
          esperado: pendente,
          recebidoAntes,
          contado,
          diferenca: dif,
          situacao,
          avaria: r.avarias[l.ordem]?.trim() ?? "",
        };
      });
  }, [r.cega, r.conferido, r.fotoDaLinha, r.linhas, r.qtds, r.avarias]);

  const divergentes = useMemo(() => conferenciaLinhas.filter((d) => d.situacao !== "ok"), [conferenciaLinhas]);
  const semDivergencia = useMemo(() => conferenciaLinhas.filter((d) => d.situacao === "ok"), [conferenciaLinhas]);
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
    ...(!r.cega && podeReceber && !r.enviando
      ? [{ rotulo: "Receber o restante", icone: Package, aoTocar: () => void confirmarReceberRestante() }]
      : []),
    ...(r.sujo && !r.enviando ? [{ rotulo: "Limpar contagem", icone: Trash, perigo: true, aoTocar: () => void confirmarLimpar() }] : []),
  ];

  const acoesTopoContar: [AcaoTopo?, AcaoTopo?] = [
    podeReceber && r.feito === null && !r.enviando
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
    if (etapaAtual === "conferir" && r.info.data) {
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
    if (etapaAtual === "conferir") {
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
            falta: r.contados.length === 0 ? { texto: "Conte um item", ir: focarPrimeiroItem } : null,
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
          falta: r.escolhidos.length === 0 && !r.reenvio ? { texto: "Informe um item", ir: focarPrimeiroItem } : null,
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
      <CamadaEtapa ativa={open && etapaAtual === "conferir" && r.feito === null && !r.enviando} aoVoltar={voltarParaContar} />
      {r.gerenteNode}
      {confirmNode}
      {perguntaSaida.node}

      <div className="cel cel-tela">
        {renderTopo()}

        <div className="cel-corpo">
          {r.envioSemResposta && !r.enviando && r.feito === null && (
            <p className="rec-alerta" role="status" data-testid="recebimento-sem-resposta">
              {MSG_ENVIO_SEM_RESPOSTA}
            </p>
          )}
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
                {r.feito.observacao && <p className="rec-feito-obs">{r.feito.observacao}</p>}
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
                            { titulo: "Nesta entrega", valor: comUnidade(qtd(it.quantidade), it.unidade) },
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
          ) : etapaAtual === "conferir" ? (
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
                          secundaria={d.recebidoAntes > 0 ? `Já recebido antes: ${comUnidade(qtd(d.recebidoAntes), d.unidade)}` : undefined}
                          colunas={[
                            { titulo: d.esperadoLabel, valor: comUnidade(qtd(d.esperado), d.unidade) },
                            { titulo: r.cega ? "Contado" : "Nesta entrega", valor: comUnidade(qtd(d.contado), d.unidade) },
                            {
                              titulo: "Divergência",
                              valor: `${d.situacao === "falta" ? "−" : "+"} ${comUnidade(qtd(Math.abs(d.diferenca)), d.unidade)}`,
                              tom: "aviso",
                            },
                          ]}
                        >
                          <span className="rec-div-nota rec-div-alerta">
                            {d.situacao === "falta" ? "Continua pendente na compra" : "Excede o pedido"}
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
                          secundaria={d.recebidoAntes > 0 ? `Já recebido antes: ${comUnidade(qtd(d.recebidoAntes), d.unidade)}` : undefined}
                          colunas={[
                            { titulo: d.esperadoLabel, valor: comUnidade(qtd(d.esperado), d.unidade) },
                            { titulo: r.cega ? "Contado" : "Nesta entrega", valor: comUnidade(qtd(d.contado), d.unidade) },
                            { titulo: "Divergência", valor: "Nenhuma", tom: "ok" },
                          ]}
                        >
                          {d.avaria && <small className="rec-div-nota rec-div-alerta">Avaria: {d.avaria}</small>}
                        </LinhaProduto>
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
                      autoComplete="off"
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
                <CamposNfeObs
                  nfe={r.nfe}
                  obs={r.obs}
                  aoMudarNfe={r.setNfe}
                  aoMudarObs={r.setObs}
                  erros={r.errosGerais}
                  nfeRef={campoNfeRef}
                  obsRef={campoObsRef}
                />
              </Recolhivel>

              {r.erro && (
                <p className="rec-alerta" role="alert">
                  {r.erro}
                </p>
              )}
            </div>
          ) : (
            <>
              {r.rascunhoRecuperado && (
                <p className="rec-recuperado" role="status" data-testid="rec-rascunho-recuperado">
                  Contagem anterior recuperada.
                </p>
              )}

              {r.embalagensComErro.length > 0 && (
                <ErroApoio consultas={r.embalagensComErro.map((q) => [q, "as embalagens dos produtos"] as const)} />
              )}

              <Leitor
                compacto
                ativa={cameraAtiva}
                pausado={pausadoRef}
                repetirApos={2000}
                aoLer={processarLeitura}
                resultado={feedback}
                classeResultado={feedbackTipo === "ok" ? "rec-res-ok" : feedbackTipo === "erro" ? "rec-res-erro" : undefined}
                rotuloCampo="Código de barras lido"
                placeholderCampo="Digitar o código"
                rotuloBotao="Ler código"
                testidCampo="leitor-codigo"
                testidResultado="rec-feedback"
              />

              {r.cega ? (
                <p className="rec-nota" data-testid="rec-aviso-cega">
                  Conferência cega: conte a mercadoria e informe a quantidade de cada item (zero, se não recebido). O pedido só aparece após confirmar a contagem.
                </p>
              ) : (
                <p className="rec-nota">A quantidade é informada na unidade da compra; o recebimento não altera o financeiro.</p>
              )}

              {ultimoLinha && (
                <section className="cel-cartao" data-testid="rec-ultimo-lido">
                  <p className="rec-ultimo-titulo">Último item lido</p>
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
                                    autoComplete="off"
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
        <CamposNfeObs
          nfe={r.nfe}
          obs={r.obs}
          aoMudarNfe={r.setNfe}
          aoMudarObs={r.setObs}
          erros={r.errosGerais}
        />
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
              O código <span className="mono">{ambiguo.codigo}</span> corresponde a mais de um item desta compra. Selecione o item recebido:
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
                    <FotoProduto id={c.linha.foto_id} />
                    <span className="rec-cand-texto">
                      <strong>{c.linha.nome}</strong>
                      <small>
                        {juntar(
                          `Linha ${c.linha.ordem}`,
                          c.linha.codigo,
                          c.embalagem && `Embalagem ${c.embalagem.sigla}`,
                          c.embalagem && `Quantidade: ${comUnidade(qtd(c.delta), c.linha.unidade)}`,
                        )}
                      </small>
                    </span>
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
