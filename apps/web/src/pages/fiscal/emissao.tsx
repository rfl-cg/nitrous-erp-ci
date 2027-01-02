import { ehStatus, msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { useDebouncedValor } from "../../lib/debounce";
import { imprimirDocumento } from "../../lib/documentos";
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useSaidaDaFolha } from "./folha";
import { dataHoraBR, digits } from "../../lib/format";
import { api } from "../../lib/session";
import { useAgora } from "../../lib/agora";
// UX-22d: nos modais de um campo só, o erro da gravação leva ao campo (`useErroNoCampo`, sobre o `useIrParaErro`)
import { useErroNoCampo } from "../../lib/ir-para-erro";
import { Empty, Field, ListaTruncada, Modal, Select, Spinner, useConfirm, useToast, Textarea } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { fraseAmbiente, MODELO, Selo, useConfigFiscal, type Modelo, type Nota } from "./comum";
import { useModoUI } from "../../shell/modo-ui";
import { ComMicrofone } from "../../ui/Microfone";

const rota = (modelo: Modelo) => MODELO[modelo].api;

/** Abre a impressão do DANFE (uma ou várias notas) numa aba, sem o menu. `seBloqueada` (UX-40): passe `avisoPopupBloqueado(toast)` para avisar e ficar na tela. */
export const imprimirDanfe = (modelo: Modelo, ids: string[], seBloqueada?: () => void) => imprimirDocumento(`/imprimir/danfe?modelo=${modelo}&ids=${ids.join(",")}`, undefined, seBloqueada);

/** O que a SEFAZ respondeu, em uma frase para o aviso na tela. */
export function resumoEmissao(n: Pick<Nota, "status" | "numero" | "motivo" | "simulado"> & { com_alerta?: boolean }, nome: string) {
  if (n.status === "autorizada")
    return { texto: `${nome} nº ${n.numero} autorizada${n.com_alerta ? " com alerta da SEFAZ (confira os avisos na nota)" : ""}${n.simulado ? " (simulação, sem valor fiscal)" : ""}`, erro: false };
  if (n.status === "denegada") return { texto: `${nome} nº ${n.numero} denegada: ${n.motivo}`, erro: true };
  if (n.status === "rejeitada") return { texto: `${nome} nº ${n.numero} rejeitada: ${n.motivo}`, erro: true };
  return { texto: `${nome} nº ${n.numero}: ${n.status}`, erro: false };
}

/** Emitir, consultar e emitir em lote: os resultados voltam na própria nota (autorizada, rejeitada ou denegada). */
export function useEmissao(modelo: Modelo) {
  const M = MODELO[modelo];
  const qc = useQueryClient();
  const toast = useToast();
  const invalidar = (id?: string) => {
    qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
    if (id) {
      qc.invalidateQueries({ queryKey: ["fiscal-nota", modelo, id] });
      qc.invalidateQueries({ queryKey: ["fiscal-nota-eventos", modelo, id] });
      qc.invalidateQueries({ queryKey: ["fiscal-nota-envios", modelo, id] });
    }
  };
  const [conferindo, setConferindo] = useEstadoDaTela<string | null>(`emissao:${modelo}:conferindo`, null);
  const emitir = async (id: string): Promise<Nota | null> => {
    try {
      const n = await api.call(api.client.POST(`${rota(modelo)}/{id}/emitir` as "/fiscal/nfe/{id}/emitir", { params: { path: { id } } }));
      const r = resumoEmissao(n, M.nome);
      toast(r.texto, r.erro ? "erro" : undefined);
      invalidar(id);
      return n;
    } catch (e) {
      toast(msgErroSimples(e, `Não foi possível emitir a ${M.nome} agora.`), "erro");
      invalidar(id);
      // A validação recusou a nota (422): abre o painel «Conferir antes de emitir» com cada problema e a correção.
      if (ehStatus(e, 422)) setConferindo(id);
      return null;
    }
  };
  const consultar = async (id: string) => {
    try {
      const c = await api.call(api.client.POST(`${rota(modelo)}/{id}/consultar` as "/fiscal/nfe/{id}/consultar", { params: { path: { id } } }));
      toast(`SEFAZ: ${c.motivo || `código ${c.cstat}`}${c.atualizada ? " — a nota foi atualizada." : ""}`);
      invalidar(id);
      return c;
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível consultar a SEFAZ agora."), "erro");
      return null;
    }
  };
  const emitirLote = async (ids: string[]) => {
    try {
      const r = await api.call(api.client.POST(`${rota(modelo)}/emitir-lote` as "/fiscal/nfe/emitir-lote", { body: { ids } }));
      invalidar();
      return r;
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível emitir as notas agora."), "erro");
      return null;
    }
  };
  const painel = <ConferirModal modelo={modelo} id={conferindo} onClose={() => setConferindo(null)} />;
  return { emitir, consultar, emitirLote, invalidar, conferir: setConferindo, painel };
}

const ROTULO_STATUS: Record<string, { nome: string; cor: string }> = {
  autorizada: { nome: "Autorizada", cor: "verde" },
  rejeitada: { nome: "Rejeitada", cor: "laranja" },
  denegada: { nome: "Denegada", cor: "vermelho" },
  rascunho: { nome: "Não enviada", cor: "cinza" },
};

/** Resultado de "Emitir selecionadas": cada nota com o que a SEFAZ (ou a validação) respondeu. */
export function ResultadoLote({ resultados, onClose }: { resultados: { id: string; numero: number; status: string; motivo: string; erro: string }[] | null; onClose: () => void }) {
  return (
    <Modal open={!!resultados} onClose={onClose} title="Resultado da emissão" footer={<button className="btn primary" onClick={onClose}>Fechar</button>}>
      <ul className="fis-res" data-testid="resultado-lote">
        {(resultados ?? []).map((r) => (
          <li key={r.id}>
            <b className="mono">nº {r.numero}</b>
            <div>
              <Selo s={ROTULO_STATUS[r.status] ?? { nome: r.status, cor: "cinza" }} />
              <small>{r.erro || r.motivo || "—"}</small>
            </div>
          </li>
        ))}
      </ul>
    </Modal>
  );
}

/** Gera o rascunho da nota de regularização do estoque (RICMS-BA, art. 92, § 1º) de uma nota que já não pode ser cancelada. */
export function RegularizarModal({ modelo, nota, onClose, onGerada }: { modelo: Modelo; nota: { id: string; numero: number; prazo_regularizacao?: string | null } | null; onClose: () => void; onGerada: (id: string) => void }) {
  const M = MODELO[modelo];
  const toast = useToast();
  const qc = useQueryClient();
  const [motivo, setMotivo] = useEstadoDaTela(`regularizar:${nota?.id}:motivo`, "");
  const [erro, setErro, falhou] = useErroNoCampo();
  const tam = Array.from(motivo.trim()).length;
  const fechar = () => {
    setMotivo("");
    setErro("");
    onClose();
  };
  const { executar: gerar, ocupado: enviando } = useAcaoUnicaDaTela(`regularizar:${nota?.id}`, async () => {
    if (!nota) return;
    setErro("");
    try {
      const n = await api.call(api.client.POST(`${rota(modelo)}/{id}/regularizar` as "/fiscal/nfe/{id}/regularizar", { params: { path: { id: nota.id } }, body: { motivo: motivo.trim() } }));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast(`Rascunho de regularização nº ${n.numero} criado`);
      saida.liberar();
      fechar();
      onGerada(n.id);
    } catch (e) {
      falhou(msgErroSimples(e, "Não foi possível gerar a nota de regularização."));
    }
  });
  const saida = useSaidaDaFolha(!!motivo.trim(), fechar);
  return (
    <>
    <Modal
      open={!!nota}
      onClose={saida.fechar}
      title={nota ? `Regularizar o estoque da ${M.nome} nº ${nota.numero}` : ""}
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>Voltar</button>
          <button className="btn primary" onClick={() => void gerar()} disabled={enviando || tam < 15 || tam > 255} data-testid="confirmar-regularizacao">
            {enviando ? "Gerando…" : "Gerar nota de regularização"}
          </button>
        </>
      }
    >
      <p style={{ marginTop: 0, color: "var(--text-2)" }}>
        O prazo de cancelamento expirou. Se a mercadoria não circulou, gere uma NF-e de sentido contrário com os mesmos itens, a chave da nota original e o motivo nas informações complementares (RICMS-BA, art. 92, §§ 1º e 2º).
        {nota?.prazo_regularizacao && <> Emita até {dataHoraBR(nota.prazo_regularizacao).slice(0, 10)}.</>} O rascunho é aberto para conferência da natureza, do destinatário e dos CFOP antes da emissão.
      </p>
      <Field label="Motivo" req error={erro} hint="De 15 a 255 caracteres.">
        <Textarea rows={3} value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={255} aria-label="Motivo da regularização" data-testid="motivo-regularizacao" />
      </Field>
      <div className="fis-contador">{tam}/255</div>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}

/** Cancelar a nota autorizada: justificativa de 15 a 255 caracteres, dentro do prazo. */
export function CancelarModal({ modelo, nota, onClose, onFeito }: { modelo: Modelo; nota: { id: string; numero: number; ambiente?: number; prazo_cancelamento?: string | null; substituicao?: { prazo: string; lojaId: string; vinculada?: string } } | null; onClose: () => void; onFeito: () => void }) {
  const M = MODELO[modelo];
  const toast = useToast();
  const [just, setJust] = useEstadoDaTela(`cancelar:${nota?.id}:just`, "");
  const [erro, setErro, falhou] = useErroNoCampo();
  const id = nota?.id;
  const modo = nota?.substituicao;
  const [busca, setBusca] = useEstadoDaTela(`cancelar:${nota?.id}:busca`, "");
  const [substitutaId, setSubstitutaId] = useEstadoDaTela(`cancelar:${nota?.id}:substituta`, "");
  const q = useDebouncedValor(busca, 250);
  const candidatas = useQuery({
    queryKey: ["fiscal-notas", "substitutas", id, modo?.lojaId, q],
    enabled: !!id && !!modo,
    queryFn: () => api.call(api.client.GET("/fiscal/nfce", {
      params: { query: { loja_id: modo!.lojaId, substituta_de: id!, q, per_page: 25 } },
    })),
  });
  const opcoes = candidatas.data?.items ?? [];
  const escolhida = substitutaId || modo?.vinculada || "";
  const podeSubstituir = !modo || opcoes.some((n) => n.id === escolhida);
  // erro-silencioso: só o aviso do tempo restante; sem ele o cancelamento segue e a API recusa a nota fora do prazo com a mensagem própria
  const consultaPrazo = useQuery({
    queryKey: ["fiscal-nota", modelo, id],
    enabled: !!id && !modo && !nota?.prazo_cancelamento,
    queryFn: () => api.call(api.client.GET(`${rota(modelo)}/{id}` as "/fiscal/nfe/{id}", { params: { path: { id: id! } } })),
  });
  const prazo = modo?.prazo ?? nota?.prazo_cancelamento ?? consultaPrazo.data?.prazo_cancelamento;
  const agora = useAgora(1000, !!prazo);
  const minutos = prazo ? Math.max(0, Math.ceil((Date.parse(prazo) - agora) / 60_000)) : null;
  const restante = minutos === null ? "" : minutos >= 60 ? `${Math.floor(minutos / 60)} h ${minutos % 60} min` : `${minutos} min`;
  const fechar = () => {
    setJust("");
    setErro("");
    setBusca("");
    setSubstitutaId("");
    onClose();
  };
  const { executar: cancelar, ocupado: enviando } = useAcaoUnicaDaTela(`cancelar:${id}`, async () => {
    if (!nota) return;
    setErro("");
    try {
      const params = { path: { id: nota.id } };
      const n = modo
        ? await api.call(api.client.POST("/fiscal/nfce/{id}/cancelar-por-substituicao", { params, body: { substituta_id: escolhida, justificativa: just.trim() } }))
        : await api.call(api.client.POST(`${rota(modelo)}/{id}/cancelar` as "/fiscal/nfe/{id}/cancelar", { params, body: { justificativa: just.trim() } }));
      toast(`${M.nome} nº ${n.numero} cancelada`);
      onFeito();
      fechar();
    } catch (e) {
      falhou(msgErroSimples(e, "Não foi possível cancelar agora."));
    }
  });
  const tam = Array.from(just.trim()).length;
  const saida = useSaidaDaFolha(!!just.trim(), fechar);
  return (
    <>
    <Modal
      open={!!nota}
      onClose={saida.fechar}
      title={nota ? `Cancelar a ${M.nome} nº ${nota.numero}${modo ? " por substituição" : ""}` : ""}
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>
            Voltar
          </button>
          <button className="btn danger" onClick={() => void cancelar()} disabled={enviando || minutos === 0 || !podeSubstituir || tam < 15 || tam > 255} data-testid="confirmar-cancelamento">
            {enviando ? "Cancelando…" : "Cancelar nota"}
          </button>
        </>
      }
    >
      {saida.celular && <p className="fis-ambiente-envio" data-testid="ambiente-envio">{fraseAmbiente(nota?.ambiente)}</p>}
      <p style={{ marginTop: 0, color: "var(--text-2)" }}>
        O cancelamento é enviado à SEFAZ e não pode ser desfeito.
        {prazo && (minutos === 0
          ? <> O prazo de cancelamento terminou em {dataHoraBR(prazo)}. Se a mercadoria não circulou, use «Regularizar estoque» no menu da nota para gerar a nota de entrada ou saída de regularização.</>
          : <> Tempo restante para cancelar: {restante} (até {dataHoraBR(prazo)}).</>)}
      </p>
      {modo && (
        <>
          <Field como="div" label="Buscar NFC-e substituta" hint="Informe o número, a chave ou o nome do destinatário.">
            <ComMicrofone aoTexto={(t) => { setBusca(t); setSubstitutaId(""); }}>
              <input aria-label="Buscar NFC-e substituta" value={busca} onChange={(e) => { setBusca(e.target.value); setSubstitutaId(""); }} />
            </ComMicrofone>
          </Field>
          <Field
            label="NFC-e substituta"
            req
            error={candidatas.isError ? msgErroLeitura(candidatas.error, "Não foi possível buscar as NFC-e.") : undefined}
            hint={candidatas.isFetching ? "Buscando…" : opcoes.length === 0 ? "Nenhuma NFC-e elegível encontrada." : "Selecione a nota emitida em contingência para a mesma operação."}
          >
            <Select
              aria-label="NFC-e substituta"
              value={podeSubstituir ? escolhida : ""}
              placeholder="Selecione a NFC-e"
              options={opcoes.map((n) => ({ value: n.id, label: `Nº ${n.numero} · série ${n.serie} · ${dataHoraBR(n.emissao)}${n.destinatario_nome ? ` · ${n.destinatario_nome}` : ""}` }))}
              onChange={(e) => setSubstitutaId(e.target.value)}
            />
          </Field>
        </>
      )}
      <Field label="Justificativa" req error={erro} hint="De 15 a 255 caracteres.">
        <Textarea rows={3} value={just} onChange={(e) => setJust(e.target.value)} maxLength={255} aria-label="Justificativa do cancelamento" data-testid="justificativa-cancelamento" />
      </Field>
      <div className="fis-contador">{tam}/255</div>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}

/** A carta mais recente que a Sefaz não recusou tem este texto: o que dizer no lugar de enviar outra. */
async function cartaIgual(id: string, texto: string): Promise<string | null> {
  const cartas = await api.call(api.client.GET("/fiscal/nfe/{id}/cartas", { params: { path: { id } } }));
  const ultima = (cartas ?? []).filter((c) => c.status !== "rejeitado").sort((a, b) => b.sequencia - a.sequencia)[0];
  if (!ultima || ultima.texto.trim() !== texto.trim()) return null;
  return ultima.status === "registrado" ? `Esta carta de correção já está registrada (nº ${ultima.sequencia}).` : "Esta carta já foi enviada e aguarda confirmação da Sefaz. Consulte a nota antes de reenviar.";
}

/** Carta de correção (CC-e): só NF-e autorizada; de 15 a 1000 caracteres, até 20 por nota. */
export function CartaModal({ nota, onClose, onFeito }: { nota: { id: string; numero: number; ambiente?: number } | null; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const [texto, setTexto] = useEstadoDaTela(`carta:${nota?.id}:texto`, "");
  const [erro, setErro, falhou] = useErroNoCampo();
  // um envio que começou e não teve resposta conhecida: até a janela fechar, confere as cartas antes de qualquer novo envio
  const [semResposta, setSemResposta] = useEstadoDaTela(`carta:${nota?.id}:semResposta`, false);
  const fechar = () => {
    setTexto("");
    setErro("");
    setSemResposta(false);
    onClose();
  };
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`carta:${nota?.id}`, async () => {
    if (!nota) return;
    setErro("");
    try {
      // no celular a resposta pode se perder no caminho, e repetir o envio criaria outra carta com o número seguinte: confere antes
      if (saida.celular || semResposta) {
        const jaHa = await cartaIgual(nota.id, texto);
        if (jaHa) {
          falhou(jaHa);
          return;
        }
      }
      setSemResposta(true);
      const c = await api.call(api.client.POST("/fiscal/nfe/{id}/carta-correcao", { params: { path: { id: nota.id } }, body: { texto: texto.trim() } }));
      setSemResposta(false);
      toast(`Carta de correção nº ${c.sequencia} registrada`);
      setTexto("");
      onFeito();
      onClose();
    } catch (e) {
      if (ehStatus(e, 422)) setSemResposta(false); // recusada com resposta: o resultado é conhecido
      falhou(msgErroSimples(e, "Não foi possível enviar a carta agora."));
    }
  });
  const tam = texto.trim().length;
  const saida = useSaidaDaFolha(!!texto.trim(), fechar);
  return (
    <>
    <Modal
      open={!!nota}
      onClose={saida.fechar}
      title={nota ? `Carta de correção da NF-e nº ${nota.numero}` : ""}
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>
            Voltar
          </button>
          <button className="btn primary" onClick={() => void enviar()} disabled={enviando || tam < 15 || tam > 1000} data-testid="enviar-carta">
            {enviando ? "Enviando…" : "Enviar carta"}
          </button>
        </>
      }
    >
      {saida.celular && <p className="fis-ambiente-envio" data-testid="ambiente-envio">{fraseAmbiente(nota?.ambiente)}</p>}
      <p style={{ marginTop: 0, color: "var(--text-2)" }}>Corrige dados da nota sem cancelar. Não se aplica a valores, base de cálculo, alíquotas, dados do destinatário que alterem o imposto nem datas.</p>
      <Field label="Correção" req error={erro} hint="De 15 a 1000 caracteres.">
        <Textarea rows={5} value={texto} onChange={(e) => setTexto(e.target.value)} maxLength={1000} aria-label="Texto da correção" data-testid="texto-carta" />
      </Field>
      <div className="fis-contador">{tam}/1000</div>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}

/**
 * Conciliar a nota que a SEFAZ já tem com outra chave (539). Duas saídas: adotar (o XML da outra chave vem da SEFAZ e só vale se for
 * idêntico a esta nota; senão a recusa mostra o que difere) ou desistir (volta a rejeitada, com outro número).
 */
export function ConciliarModal({ modelo, nota, onClose, onFeito }: { modelo: Modelo; nota: { id: string; numero: number; chave_sefaz: string; denegada: boolean } | null; onClose: () => void; onFeito: () => void }) {
  const M = MODELO[modelo];
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [erro, setErro] = useEstadoDaTela(`conciliar:${nota?.id}:erro`, "");
  const [diferencas, setDiferencas] = useEstadoDaTela<string[]>(`conciliar:${nota?.id}:diferencas`, []);
  const [enviando, setEnviando] = useEstadoDaTela<"" | "adotar" | "desistir">(`conciliar:${nota?.id}:enviando`, "");
  const [orientacao, setOrientacao] = useEstadoDaTela(`conciliar:${nota?.id}:orientacao`, "");
  const fechar = () => {
    setErro("");
    setDiferencas([]);
    setOrientacao("");
    onClose();
  };
  const conciliar = async (acao: "adotar" | "desistir") => {
    if (!nota) return;
    if (acao === "adotar" && !(await confirm("Adotar a nota da outra chave?", "A nota passa a usar o XML autorizado na SEFAZ com a outra chave. Esta ação não pode ser desfeita.", "Adotar"))) return;
    setEnviando(acao);
    setErro("");
    setDiferencas([]);
    try {
      const r = await api.call(api.client.POST(`${rota(modelo)}/{id}/conciliar` as "/fiscal/nfe/{id}/conciliar", { params: { path: { id: nota.id } }, body: { acao } }));
      toast(`${M.nome} nº ${nota.numero} ${acao === "adotar" ? "adotada: é a nota autorizada pela SEFAZ" : "abandonada"}`);
      onFeito();
      setOrientacao(r.orientacao);
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível conciliar agora."));
      if (e instanceof ApiError) {
        setDiferencas(
          Object.entries(e.fields)
            .filter(([k]) => k.startsWith("diferenca_"))
            .sort(([a], [b]) => a.localeCompare(b))
            .map(([, v]) => v),
        );
      }
    } finally {
      setEnviando("");
    }
  };
  return (
    <>
    <Modal
      open={!!nota}
      onClose={fechar}
      title={nota ? `Conciliar a ${M.nome} nº ${nota.numero}` : ""}
      footer={
        orientacao ? (
          <button className="btn primary" onClick={fechar} data-testid="fechar-conciliacao">
            Fechar
          </button>
        ) : (
          // Três botões não cabem numa linha no celular: o grupo quebra de linha (no desktop continua alinhado à direita).
          <div style={{ display: "flex", flexWrap: "wrap", gap: 8, justifyContent: "flex-end", flex: 1, minWidth: 0 }}>
            <button className="btn ghost" onClick={fechar} style={{ flex: "1 1 auto" }}>
              Voltar
            </button>
            {nota && !nota.denegada && (
              <button className="btn" onClick={() => conciliar("adotar")} disabled={!!enviando} data-testid="adotar-conciliacao" style={{ flex: "1 1 auto" }}>
                {enviando === "adotar" ? "Conferindo na SEFAZ…" : "Adotar"}
              </button>
            )}
            <button className="btn primary" onClick={() => conciliar("desistir")} disabled={!!enviando} data-testid="confirmar-conciliacao" style={{ flex: "1 1 auto" }}>
              {enviando === "desistir" ? "Conciliando…" : "Desistir desta nota"}
            </button>
          </div>
        )
      }
    >
      {orientacao ? (
        <p style={{ marginTop: 0 }} data-testid="orientacao-conciliacao">
          {orientacao}
        </p>
      ) : (
        <>
          <p style={{ marginTop: 0, color: "var(--text-2)" }}>A SEFAZ já tem esta numeração com outra chave ({nota?.denegada ? "denegada" : "autorizada"}):</p>
          <p className="mono" style={{ wordBreak: "break-all" }} data-testid="chave-sefaz">
            {nota?.chave_sefaz}
          </p>
          {!nota?.denegada && (
            <p>
              <b>Adotar.</b> Se essa chave for desta mesma nota (enviada anteriormente, sem resposta recebida), o Nitrous baixa o XML da SEFAZ e confere os dados da nota inteira, a assinatura do certificado desta loja e o protocolo. Se for idêntica, esta nota passa a ser a autorizada, com o mesmo número e o respectivo DANFE. Se houver divergência, nada é alterado e a tela exibe as diferenças.
            </p>
          )}
          <p>
            <b>Desistir desta nota.</b> A nota retorna à situação rejeitada, recebe o próximo número livre e pode ser emitida novamente; o número anterior fica consumido.
          </p>
          <p style={{ color: "var(--text-2)" }}>
            {nota?.denegada
              ? "Esta chave está denegada: uma nota denegada não pode ser cancelada."
              : "Ao desistir, a outra chave precisa ser cancelada no emissor que a autorizou, dentro do prazo da UF. A importação do XML em Notas de compras não resolve. Caso o emissor seja desconhecido, contate o contador ou o suporte."}
          </p>
          {erro && (
            <div className="note warn" data-testid="erro-conciliacao">
              <div style={{ minWidth: 0 }}>
                {erro}
                {diferencas.length > 0 && (
                  <ul style={{ margin: "8px 0 0", paddingLeft: 18, overflowWrap: "anywhere" }} data-testid="diferencas-conciliacao">
                    {diferencas.map((d) => (
                      <li key={d}>{d}</li>
                    ))}
                  </ul>
                )}
              </div>
            </div>
          )}
        </>
      )}
    </Modal>
    {node}
    </>
  );
}

/** Inutilizar uma faixa de numeração da série (e ver as já inutilizadas). */
export function InutilizarModal({ modelo, lojaId, somenteHistorico, open, onClose, onFeito }: { modelo: Modelo; lojaId?: string; somenteHistorico: boolean; open: boolean; onClose: () => void; onFeito: () => void }) {
  const M = MODELO[modelo];
  const toast = useToast();
  const [f, setF] = useEstadoDaTela(`inutilizar:${modelo}:${lojaId}`, { serie: "1", inicial: "", final: "", justificativa: "" });
  const [erro, setErro, falhou] = useErroNoCampo();
  const pulados = useQuery({ queryKey: ["fiscal-numeros-pulados", modelo, lojaId], queryFn: () => api.call(api.client.GET(`${rota(modelo)}/numeros-pulados` as "/fiscal/nfe/numeros-pulados", { params: { query: { loja_id: lojaId } } })), enabled: open && somenteHistorico });
  const lista = useQuery({ queryKey: ["fiscal-inutilizacoes", modelo, lojaId], queryFn: () => api.call(api.client.GET(`${rota(modelo)}/inutilizacoes` as "/fiscal/nfe/inutilizacoes", { params: { query: { loja_id: lojaId } } })), enabled: open });
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`inutilizar:${modelo}:${lojaId}`, async () => {
    setErro("");
    try {
      const r = await api.call(
        api.client.POST(`${rota(modelo)}/inutilizar` as "/fiscal/nfe/inutilizar", { body: { loja_id: lojaId, serie: Number(f.serie) || 0, inicial: Number(f.inicial) || 0, final: Number(f.final) || Number(f.inicial) || 0, justificativa: f.justificativa.trim() } }),
      );
      toast(r.status === "homologada" ? "Numeração inutilizada" : `A SEFAZ recusou: ${r.motivo}`, r.status === "homologada" ? undefined : "erro");
      setF({ ...f, inicial: "", final: "", justificativa: "" });
      lista.refetch();
      onFeito();
    } catch (e) {
      falhou(msgErroSimples(e, "Não foi possível inutilizar agora."));
    }
  });
  const tam = f.justificativa.trim().length;
  const celular = useModoUI() === "celular";
  const { confirm, node } = useConfirm();
  // erro-silencioso: sem a configuração, a pergunta diz que o ambiente não foi identificado
  const config = useConfigFiscal(lojaId, false, { enabled: open && celular && !somenteHistorico && !!lojaId });
  // no celular a inutilização pergunta antes, com a série, a faixa e o ambiente: não há como desfazer
  const pedirInutilizacao = async () => {
    const inicial = Number(f.inicial);
    const final = Number(f.final) || inicial;
    if (celular && final >= inicial) {
      const quantos = final - inicial + 1;
      const faixa = quantos === 1 ? `número ${inicial} (1 número)` : `números ${inicial} a ${final} (${quantos} números)`;
      const ambiente = modelo === 65 ? config.data?.nfce.ambiente : config.data?.nfe.ambiente;
      if (!(await confirm(`Inutilizar a numeração da ${M.nome}?`, `${fraseAmbiente(ambiente)} Série ${Number(f.serie) || 0}, ${faixa}. Esta ação não pode ser desfeita.`, "Inutilizar numeração", true, "Cancelar", true))) return;
    }
    await enviar();
  };
  return (
    <>
    <Modal open={open} onClose={onClose} wide title={somenteHistorico ? `Numerações inutilizadas de ${M.nome}` : `Inutilizar numeração de ${M.nome}`} footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
      {somenteHistorico ? (
        <>
          <p className="muted">A SEFAZ-BA não exige mais a inutilização de números pulados para NF-e e NFC-e (Ajuste SINIEF 38/2026 e 40/2026, desde 11/11/2026) e não a recebe. O relatório abaixo é o controle da numeração: lista as faixas de número sem nota.</p>
          <h4 style={{ margin: "12px 0 6px" }}>Números pulados</h4>
          <CorpoDaLista
            q={pulados}
            oque="os números pulados"
            vazio={!pulados.data?.series.length || pulados.data.series.every((x) => x.total_pulados === 0) ? <p className="muted" style={{ margin: 0 }} data-testid="sem-numeros-pulados">Nenhum número pulado nas séries desta loja.</p> : null}
          >
            <div className="table-wrap">
              <table aria-label="Números pulados" data-testid="lista-numeros-pulados">
                <thead><tr><th>Série</th><th>De</th><th>Até</th><th className="num">Quantidade</th></tr></thead>
                <tbody>
                  {(pulados.data?.series ?? []).flatMap((x) => x.pulados.map((f) => (
                    <tr key={`${x.serie}-${f.inicial}`}>
                      <td>{x.serie}</td><td className="num">{f.inicial}</td><td className="num">{f.final}</td><td className="num">{f.quantidade}</td>
                    </tr>
                  )))}
                </tbody>
              </table>
            </div>
          </CorpoDaLista>
        </>
      ) : (
        <>
          <p style={{ marginTop: 0, color: "var(--text-2)" }}>Informa à SEFAZ números que não serão usados (por exemplo, uma falha que pulou a sequência). Números de notas autorizadas não entram.</p>
          <div className="fgrid g4">
            <Field label="Série" req>
              <input className="num" value={f.serie} onChange={(e) => setF({ ...f, serie: digits(e.target.value) })} aria-label="Série" />
            </Field>
            <Field label="Número inicial" req>
              <input className="num" value={f.inicial} onChange={(e) => setF({ ...f, inicial: digits(e.target.value) })} aria-label="Número inicial" data-testid="inutilizar-inicial" />
            </Field>
            <Field label="Número final" hint="Vazio = apenas o inicial">
              <input className="num" value={f.final} onChange={(e) => setF({ ...f, final: digits(e.target.value) })} aria-label="Número final" data-testid="inutilizar-final" />
            </Field>
          </div>
          <Field label="Justificativa" req error={erro} hint="De 15 a 255 caracteres.">
            <Textarea rows={2} value={f.justificativa} onChange={(e) => setF({ ...f, justificativa: e.target.value })} maxLength={255} aria-label="Justificativa da inutilização" data-testid="inutilizar-justificativa" />
          </Field>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <span className="fis-contador">{tam}/255</span>
            <button className="btn primary" onClick={() => void pedirInutilizacao()} disabled={enviando || !f.inicial || tam < 15} data-testid="confirmar-inutilizacao">
              {enviando ? "Enviando…" : "Inutilizar"}
            </button>
          </div>
        </>
      )}
      <h4 style={{ margin: "16px 0 6px" }}>Numerações inutilizadas</h4>
      <CorpoDaLista
        q={lista}
        oque="as numerações inutilizadas"
        vazio={(lista.data ?? []).length === 0 ? <p className="muted" style={{ margin: 0 }}>Nenhuma numeração inutilizada nesta loja.</p> : null}
      >
        <div className="table-wrap">
          <table aria-label="Numerações inutilizadas" data-testid="lista-inutilizacoes">
            <thead>
              <tr>
                <th>Série</th>
                <th>Ambiente</th>
                <th>Faixa</th>
                <th>Situação</th>
                <th>Justificativa</th>
                <th>Em</th>
              </tr>
            </thead>
            <tbody>
              {(lista.data ?? []).map((x) => (
                <tr key={x.id}>
                  <td className="mono">{x.serie}</td>
                  <td>{x.ambiente === 1 ? "Produção" : "Homologação"}</td>
                  <td className="mono">{x.inicial === x.final ? x.inicial : `${x.inicial} a ${x.final}`}</td>
                  <td>
                    <Selo s={x.status === "homologada" ? { nome: "Homologada", cor: "verde" } : { nome: "Recusada", cor: "laranja" }} />
                  </td>
                  <td>{x.justificativa}</td>
                  <td>{dataHoraBR(x.criado_em)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </CorpoDaLista>
    </Modal>
    {node}
    </>
  );
}

// «pendente» é a carta enviada sem resposta da SEFAZ: ela pode estar registrada, e mostrá-la como recusada faria a pessoa enviar outra.
const SITUACAO_CARTA: Record<string, { nome: string; cor: string }> = {
  registrado: { nome: "Registrada", cor: "verde" },
  pendente: { nome: "Aguardando confirmação da SEFAZ", cor: "amarelo" },
  rejeitado: { nome: "Recusada", cor: "laranja" },
};

/** Todas as cartas de correção da loja (Mais ações › Cartas de correção). */
export function CartasModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const lista = useQuery({ queryKey: ["fiscal-cartas"], queryFn: () => api.callTruncada(api.client.GET("/fiscal/nfe-cartas", { params: { query: {} } })), enabled: open });
  const cartas = lista.data?.itens ?? [];
  return (
    <Modal open={open} onClose={onClose} wide title="Cartas de correção" footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
      <CorpoDaLista
        q={lista}
        oque="as cartas de correção"
        vazio={cartas.length === 0 ? <Empty title="Nenhuma carta de correção" text="As cartas enviadas das NF-e autorizadas aparecem aqui." /> : null}
      >
        <>
          {lista.data?.truncada && <ListaTruncada teto={lista.data.truncada} />}
          <div className="table-wrap">
            <table aria-label="Cartas de correção" data-testid="lista-cartas">
              <thead>
                <tr>
                  <th>NF-e</th>
                  <th>Carta</th>
                  <th>Correção</th>
                  <th>Situação</th>
                  <th>Em</th>
                </tr>
              </thead>
              <tbody>
                {cartas.map((c) => (
                  <tr key={c.id}>
                    <td className="mono">{c.nota_numero}</td>
                    <td className="mono">{c.sequencia}</td>
                    <td>{c.texto}</td>
                    <td>
                      <Selo s={SITUACAO_CARTA[c.status]} />
                      {c.status !== "registrado" && <small className="muted"> {c.motivo}</small>}
                    </td>
                    <td>{dataHoraBR(c.criado_em)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      </CorpoDaLista>
    </Modal>
  );
}


/**
 * X-37: vínculo de pagamento depois da autorização (evento 110300) e cancelamento do vínculo (110001). A tela só aparece com a chave
 * «vincular_pagamento» ligada na loja (o split payment vale a partir de 2027). Um vínculo «pendente» é um envio sem resposta confirmada:
 * «Conferir com a SEFAZ» consulta a nota e registra o evento ou o libera para novo envio.
 */
const SITUACAO_VINCULO: Record<string, { nome: string; cor: string }> = {
  registrado: { nome: "Vinculada", cor: "verde" },
  pendente: { nome: "Sem confirmação", cor: "amarelo" },
  rejeitado: { nome: "Recusada", cor: "laranja" },
};

export function VinculoPagamentoModal({ permitirNovo = true, modelo, nota, onClose, onFeito }: { permitirNovo?: boolean; modelo: Modelo; nota: { id: string; numero: number; ambiente?: number } | null; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [transacao, setTransacao] = useEstadoDaTela(`vinculo:${nota?.id}:transacao`, "");
  const [erro, setErro, falhou] = useErroNoCampo();
  const [ocupado, setOcupado] = useEstadoDaTela(`vinculo:${nota?.id}:ocupado`, "");
  const id = nota?.id ?? "";
  const rotaVinculo = `${rota(modelo)}/{id}/vinculos-pagamento`;
  const vinculos = useQuery({
    queryKey: ["fiscal-nota-vinculos", modelo, id],
    enabled: !!nota,
    queryFn: () => api.call(api.client.GET(rotaVinculo as "/fiscal/nfe/{id}/vinculos-pagamento", { params: { path: { id } } })),
  });
  const transacoes = useQuery({
    queryKey: ["fiscal-transacoes-vinculo"],
    enabled: !!nota && permitirNovo,
    queryFn: () => api.call(api.client.GET("/fiscal/transacoes-pagamento", { params: { query: { per_page: 100 } } })),
  });
  const vigentes = new Set((vinculos.data ?? []).filter((v) => v.status !== "rejeitado" && v.cancelamento?.status !== "registrado").map((v) => v.transacao_id));
  const opcoes = (transacoes.data?.items ?? []).filter((t) => !vigentes.has(t.id)).map((t) => ({ value: t.id, label: `${t.id_transacao} · ${t.meio_nome}` }));
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["fiscal-nota-vinculos", modelo, id] });
    qc.invalidateQueries({ queryKey: ["fiscal-transacoes-vinculo"] });
    onFeito();
  };
  const fechar = () => {
    setErro("");
    setTransacao("");
    onClose();
  };
  const executar = async (chave: string, fn: () => Promise<unknown>, ok: string) => {
    setOcupado(chave);
    setErro("");
    try {
      await fn();
      toast(ok);
    } catch (e) {
      falhou(msgErroSimples(e, "Não foi possível comunicar com a SEFAZ agora."));
    } finally {
      setOcupado("");
      atualizar();
    }
  };
  const celular = useModoUI() === "celular";
  const vincular = () =>
    executar("novo", () => api.call(api.client.POST(rotaVinculo as "/fiscal/nfe/{id}/vinculos-pagamento", { params: { path: { id } }, body: { transacao_id: transacao } })).then(() => setTransacao("")), "Vínculo de pagamento registrado na SEFAZ");
  const cancelar = async (vinculoId: string, idTransacao: string) => {
    if (!(await confirm("Cancelar este vínculo?", `A transação ${idTransacao} será desvinculada da nota. Os demais vínculos não são alterados.`, "Cancelar vínculo", true))) return;
    await executar(vinculoId, () => api.call(api.client.POST(`${rotaVinculo}/{vinculo_id}/cancelar` as "/fiscal/nfe/{id}/vinculos-pagamento/{vinculo_id}/cancelar", { params: { path: { id, vinculo_id: vinculoId } } })), "Vínculo cancelado na SEFAZ");
  };
  const conferir = (vinculoId: string) =>
    executar(vinculoId, () => api.call(api.client.POST(`${rotaVinculo}/{vinculo_id}/conferir` as "/fiscal/nfe/{id}/vinculos-pagamento/{vinculo_id}/conferir", { params: { path: { id, vinculo_id: vinculoId } } })), "Situação conferida com a SEFAZ");
  return (
    <>
      <Modal open={!!nota} onClose={fechar} wide title={nota ? `Vínculo de pagamento da nota nº ${nota.numero}` : ""} footer={<button className="btn ghost" onClick={fechar}>Fechar</button>}>
        {celular && <p className="fis-ambiente-envio" data-testid="ambiente-envio">{fraseAmbiente(nota?.ambiente)}</p>}
        <p style={{ marginTop: 0, color: "var(--text-2)" }}>Vincula uma transação de pagamento (Pix, boleto, TED) à nota já autorizada, para o split payment. O vínculo pode ser cancelado sem alterar a nota.</p>
        {permitirNovo ? (
          <>
        <Field label="Transação de pagamento" error={erro} hint={opcoes.length === 0 && !transacoes.isLoading && !opcoesFalharam(transacoes) ? "Nenhuma transação livre. Cadastre em Fiscal › Impostos e certificado." : "São exibidas apenas as transações não vinculadas a esta nota."}>
          <Select aria-label="Transação de pagamento" value={transacao} placeholder="Selecione a transação" options={opcoes} onChange={(e) => setTransacao(e.target.value)} data-testid="vinculo-transacao" />
          <ErroOpcoes q={transacoes} oque="as transações de pagamento" />
        </Field>
        <div style={{ display: "flex", justifyContent: "flex-end", margin: "8px 0 16px" }}>
          <button className="btn primary" onClick={vincular} disabled={!transacao || ocupado !== ""} data-testid="vinculo-enviar">
            {ocupado === "novo" ? "Enviando…" : "Vincular à nota"}
          </button>
        </div>
          </>
        ) : (
          <p style={{ color: "var(--text-2)" }} data-testid="vinculo-so-conferir">A opção «Vincular pagamento» da loja está desativada: é possível conferir e cancelar os vínculos já enviados, mas não criar novos.</p>
        )}
        <CorpoDaLista
          q={vinculos}
          oque="os vínculos da nota"
          vazio={(vinculos.data ?? []).length === 0 ? <Empty title="Nenhum vínculo enviado" text="Os vínculos desta nota aparecem aqui." /> : null}
        >
          <div data-testid="lista-vinculos">
            {(vinculos.data ?? []).map((v) => {
              const cancelado = v.cancelamento?.status === "registrado";
              const cancelPendente = v.cancelamento?.status === "pendente";
              const selo = cancelado ? { nome: "Cancelado", cor: "cinza" } : cancelPendente ? { nome: "Cancelamento sem confirmação", cor: "amarelo" } : SITUACAO_VINCULO[v.status];
              return (
                <div key={v.id} className="fis-evento fis-vinculo" data-testid={`vinculo-${v.sequencia}`}>
                  <div style={{ flex: "1 1 220px", minWidth: 0 }}>
                    <b className="mono" style={{ overflowWrap: "anywhere" }}>{v.id_transacao}</b>
                    <small>
                      {v.meio_nome} · seq. {v.sequencia} · {dataHoraBR(v.criado_em)}
                      {v.protocolo ? ` · prot. ${v.protocolo}` : ""}
                    </small>
                    {v.status !== "registrado" && v.motivo && <small>{v.motivo}</small>}
                    {v.cancelamento && v.cancelamento.status !== "registrado" && v.cancelamento.motivo && <small>{v.cancelamento.motivo}</small>}
                  </div>
                  <Selo s={selo} />
                  <div className="fis-vinculo-acoes">
                    {v.pode_cancelar && (
                      <button className="btn" onClick={() => cancelar(v.id, v.id_transacao)} disabled={ocupado !== ""} data-testid={`vinculo-cancelar-${v.sequencia}`}>
                        {ocupado === v.id ? "Enviando…" : "Cancelar vínculo"}
                      </button>
                    )}
                    {(v.status === "pendente" || cancelPendente) && (
                      <button className="btn" onClick={() => conferir(v.id)} disabled={ocupado !== ""} data-testid={`vinculo-conferir-${v.sequencia}`}>
                        {ocupado === v.id ? "Consultando…" : "Conferir com a SEFAZ"}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </CorpoDaLista>
      </Modal>
      {node}
    </>
  );
}


/** FIS-01: «Conferir antes de emitir». Lista cada problema da nota com o campo e a correção; erro impede a emissão, aviso deixa seguir. */
export function ConferirModal({ modelo, id, onClose }: { modelo: Modelo; id: string | null; onClose: () => void }) {
  const M = MODELO[modelo];
  const nav = useNavigate();
  const q = useQuery({
    queryKey: ["fiscal-conferir", modelo, id],
    enabled: !!id,
    staleTime: 0,
    queryFn: () => api.call(api.client.GET(`${rota(modelo)}/{id}/conferir` as "/fiscal/nfe/{id}/conferir", { params: { path: { id: id! } } })),
  });
  const c = q.data;
  const corrigir = () => id && nav({ to: `${M.rota}/${id}/editar`, search: { conferir: 1 } as never });
  return (
    <Modal open={!!id} onClose={onClose} title={`Conferir a ${M.nome} antes de emitir`} footer={<><button className="btn ghost" onClick={onClose}>Fechar</button><button className="btn primary" onClick={corrigir} data-testid="conferir-corrigir">Corrigir a nota</button></>}>
      {q.isLoading && <Spinner />}
      {q.isError && <p className="note warn">Não foi possível conferir a nota agora.</p>}
      {c && c.problemas.length === 0 && <p data-testid="conferir-ok" style={{ margin: 0 }}>Nenhum problema encontrado. A nota pode ser emitida.</p>}
      {c && c.problemas.length > 0 && (
        <>
          <p style={{ marginTop: 0, color: "var(--text-2)" }} data-testid="conferir-resumo">
            {c.erros > 0 ? `${c.erros} ${c.erros === 1 ? "erro impede" : "erros impedem"} a emissão` : "Nenhum erro: a nota pode ser emitida"}
            {c.avisos > 0 && ` · ${c.avisos} ${c.avisos === 1 ? "aviso" : "avisos"}`}.
          </p>
          <ul className="fis-conferir" data-testid="conferir-lista">
            {c.problemas.map((p, i) => (
              <li key={`${p.regra}-${p.campo}-${i}`}>
                <button type="button" className="fis-conferir-linha" onClick={corrigir} data-gravidade={p.gravidade} data-testid={`conferir-${p.regra}`}>
                  <Selo s={p.gravidade === "erro" ? { nome: "Erro", cor: "vermelho" } : { nome: "Aviso", cor: "amarelo" }} />
                  <span className="fis-conferir-texto">
                    <b>{p.mensagem}</b>
                    <small>{p.correcao}</small>
                    <small className="muted">{p.cstat ? `Rejeição ${p.cstat} · ` : ""}{p.fonte}</small>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Modal>
  );
}
