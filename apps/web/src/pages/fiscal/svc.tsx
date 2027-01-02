import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useSaidaDaFolha } from "./folha";
// svc-55: NF-e pelo servidor de contingência (SVC-AN/SVC-RS, NT 2013.007). Nada é automático: o botão só aparece quando a
// SEFAZ da UF não respondeu e a SVC está ativa, e a emissão pede justificativa e confirmação.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ArrowsClockwise, PaperPlaneTilt } from "@phosphor-icons/react";
import { useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { dataHoraBR } from "../../lib/format";
import { useErroNoCampo } from "../../lib/ir-para-erro";
import { api, useCan } from "../../lib/session";
import { Field, Modal, Switch, Textarea, useToast } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { resumoEmissao } from "./emissao";
import { fraseAmbiente, type Nota } from "./comum";

/** A forma de emissão é o que aconteceu com a nota: quem a muda é a emissão (contingência), não a edição. */
export const FORMAS_EMISSAO = [
  { value: "1", label: "Emissão normal" },
  { value: "6", label: "Contingência SVC-AN" },
  { value: "7", label: "Contingência SVC-RS" },
  { value: "9", label: "Contingência offline (NFC-e)" },
];

const chaveConfig = ["fiscal-contingencia-svc"];

function useContingenciaSVC(ativa: boolean) {
  return useQuery({ queryKey: chaveConfig, enabled: ativa, queryFn: () => api.call(api.client.GET("/fiscal/nfe/contingencia-svc")) });
}

/** Chave da empresa, em Fiscal › Impostos e certificado › Configurações. Só quem administra muda; os demais veem o estado. */
export function ChaveServidorReserva() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const cfg = useContingenciaSVC(true);
  const [salvando, setSalvando] = useState(false);
  const admin = can("*");
  const mudar = async (ativa: boolean) => {
    setSalvando(true);
    try {
      qc.setQueryData(chaveConfig, await api.call(api.client.PUT("/fiscal/nfe/contingencia-svc", { body: { ativa } })));
      toast(ativa ? "Emissão pelo servidor reserva ativada" : "Emissão pelo servidor reserva desativada");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar."), "erro");
    } finally {
      setSalvando(false);
    }
  };
  if (cfg.isError) return <ErroCarregar q={cfg} oque="a contingência pelo servidor reserva" />;
  return (
    <div className="cfg-row" data-testid="cfg-servidor-reserva">
      <div>
        <b>Contingência da NF-e pelo servidor reserva (SVC)</b>
        <small>
          Aplica-se à empresa inteira e é salva imediatamente. Ativada, a NF-e sem resposta da SEFAZ da UF pode ser emitida pelo SVC-AN ou SVC-RS, apenas quando ativados pela SEFAZ, com justificativa e confirmação. {admin ? "" : "Apenas o administrador da empresa altera esta opção."}
        </small>
      </div>
      <Switch checked={cfg.data?.ativa ?? false} onChange={mudar} disabled={!admin || salvando || !cfg.data} label="Contingência da NF-e pelo servidor reserva" />
    </div>
  );
}

/** A NF-e que pode ir ao servidor reserva: de emissão normal, ainda não autorizada e com o último envio sem resposta. */
function podeIrAoServidorReserva(n: Nota) {
  return n.modelo === 55 && (n.status === "rascunho" || n.status === "rejeitada") && n.emissao_incerta && n.forma_emissao === 1 && !n.contingencia_substituta_id && !n.divergencia && !n.transmitindo;
}

/** Na nota sem resposta da SEFAZ: pergunta se o servidor reserva está disponível e oferece a emissão. */
export function OfertaServidorReserva({ n, onEmitida }: { n: Nota; onEmitida: (id: string) => void }) {
  const can = useCan();
  const elegivel = podeIrAoServidorReserva(n) && can("fiscal.notas.emitir");
  const cfg = useContingenciaSVC(elegivel);
  const ligada = elegivel && cfg.data?.ativa === true;
  const situacao = useQuery({
    queryKey: ["fiscal-nota-svc", n.id, n.atualizado_em],
    enabled: ligada,
    retry: false,
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    queryFn: () => api.call(api.client.POST("/fiscal/nfe/{id}/disponibilidade-svc", { params: { path: { id: n.id } } })),
  });
  const [aberto, setAberto] = useEstadoDaTela(`svc:${n.id}:aberto`, false);
  if (elegivel && cfg.isError) return <ErroCarregar q={cfg} oque="a contingência pelo servidor reserva" />;
  if (!ligada) return null;
  const s = situacao.data;
  return (
    <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="oferta-servidor-reserva" aria-live="polite">
      <b>{s?.disponivel ? "Servidor reserva disponível" : "Servidor reserva"}</b>
      <span>{situacao.isFetching ? "Consultando a SEFAZ e o servidor reserva…" : situacao.isError ? msgErroSimples(situacao.error, "Não foi possível consultar agora.") : s?.motivo}</span>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
        {s?.disponivel && !situacao.isFetching && (
          <button className="btn primary" onClick={() => setAberto(true)} data-testid="emitir-servidor-reserva">
            <PaperPlaneTilt className="ic" />
            Emitir pelo servidor reserva
          </button>
        )}
        <button className="btn" onClick={() => situacao.refetch()} disabled={situacao.isFetching} data-testid="verificar-servidor-reserva">
          <ArrowsClockwise className="ic" />
          Verificar novamente
        </button>
      </div>
      {s && <EmitirServidorReserva aberto={aberto} n={n} autorizador={s.autorizador} novoNumero={s.novo_numero} onClose={() => setAberto(false)} onEmitida={onEmitida} />}
    </div>
  );
}

function EmitirServidorReserva({ aberto, n, autorizador, novoNumero, onClose, onEmitida }: { aberto: boolean; n: Nota; autorizador: string; novoNumero: boolean; onClose: () => void; onEmitida: (id: string) => void }) {
  const toast = useToast();
  const [justificativa, setJustificativa] = useEstadoDaTela(`svc:${n.id}:justificativa`, "");
  const [confirmar, setConfirmar] = useEstadoDaTela(`svc:${n.id}:confirmar`, false);
  const [erro, setErro, falhou] = useErroNoCampo();
  const tam = Array.from(justificativa.trim()).length;
  const fechar = () => {
    setJustificativa("");
    setConfirmar(false);
    setErro("");
    onClose();
  };
  const { executar: emitir, ocupado: enviando } = useAcaoUnicaDaTela(`svc:${n.id}`, async () => {
    setErro("");
    try {
      const feita = await api.call(api.client.POST("/fiscal/nfe/{id}/emitir-svc", { params: { path: { id: n.id } }, body: { justificativa: justificativa.trim(), confirmar } }));
      const r = resumoEmissao(feita, "NF-e");
      toast(r.texto, r.erro ? "erro" : undefined);
      fechar();
      onEmitida(feita.id);
    } catch (e) {
      falhou(msgErroSimples(e, "Não foi possível emitir pelo servidor reserva."));
      onEmitida(n.id); // a nota pode ter mudado (a SEFAZ já a tinha, ou o envio ficou sem resposta)
    }
  });
  const saida = useSaidaDaFolha(!!justificativa.trim(), fechar);
  return (
    <>
    <Modal
      open={aberto}
      onClose={saida.fechar}
      title={`Emitir a NF-e nº ${n.numero} pelo servidor reserva (${autorizador})`}
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>
            Voltar
          </button>
          <button className="btn primary" onClick={() => void emitir()} disabled={enviando || !confirmar || tam < 15 || tam > 256} data-testid="confirmar-servidor-reserva">
            {enviando ? "Enviando…" : "Emitir pelo servidor reserva"}
          </button>
        </>
      }
    >
      {saida.celular && <p className="fis-ambiente-envio" data-testid="ambiente-envio">{fraseAmbiente(n.ambiente)}</p>}
      <p style={{ marginTop: 0, color: "var(--text-2)" }}>
        {novoNumero
          ? "A tentativa normal não teve resposta: esta NF-e é emitida com outro número, e a anterior será conciliada quando a SEFAZ voltar a responder. Se ambas forem autorizadas, cancele a que não acompanhar a mercadoria."
          : "A nota é emitida com o mesmo número, identificada como emitida em contingência."}
      </p>
      <Field label="Justificativa" req error={erro} hint="De 15 a 256 caracteres. Incluído no XML e no DANFE.">
        <Textarea rows={3} value={justificativa} onChange={(e) => setJustificativa(e.target.value)} maxLength={256} aria-label="Justificativa da contingência" data-testid="justificativa-servidor-reserva" />
      </Field>
      <div className="fis-contador">{tam}/256</div>
      <label className="fis-email-anexo">
        <input type="checkbox" checked={confirmar} onChange={(e) => setConfirmar(e.target.checked)} data-testid="confirmo-servidor-reserva" /> Confirmo que a SEFAZ não respondeu e quero emitir pelo servidor reserva
      </label>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}

/** Na NF-e emitida pelo servidor reserva: por onde saiu, desde quando, por quê e qual tentativa ela substituiu. */
export function AvisoServidorReserva({ n }: { n: Nota }) {
  const s = n.servidor_reserva;
  if (!s) return null;
  return (
    <div className="note fis-aviso reveal" style={{ marginBottom: 14 }} role="status" data-testid="aviso-servidor-reserva">
      <b>Emitida em contingência pelo servidor reserva {s.autorizador}</b>
      <span style={{ overflowWrap: "anywhere" }}>
        Desde {dataHoraBR(s.desde)}. Justificativa: {s.justificativa}
      </span>
      {s.original_id && (
        <span>
          Substitui a tentativa normal{" "}
          <Link to="/fiscal/nfe/$id" params={{ id: s.original_id }}>
            nº {s.original_numero}
          </Link>
          .
        </span>
      )}
    </div>
  );
}
