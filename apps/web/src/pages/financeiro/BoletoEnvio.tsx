import { ApiError, type Schemas } from "@nitrous/api-client";
import { PaperPlaneTilt } from "@phosphor-icons/react";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { api } from "../../lib/session";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
import { SeletorModeloDocumento, type EscolhaModeloOficial } from "../../ui/ModeloOficialCampos";
import { Field, Input, Modal, Select, Spinner } from "../../ui/ui";
import "./boletoEnvio.css";

type Item = Schemas["EnvioBoleto"];
type Conta = { id: string; numero: number };
type Canal = "email" | "whatsapp";

const msg = (e: unknown) => msgErro(e, "Não foi possível enviar.");

/**
 * BOL-01: enviar o boleto de uma conta a receber (ou de várias, em lote) ao cliente. Um passo para escolher o canal, outro com o
 * resultado de cada conta; o que já tinha sido enviado volta desmarcado e só reenvia depois de a pessoa marcar.
 */
export function EnviarBoletoModal({ contas, onClose, onDone }: { contas: Conta[]; onClose: () => void; onDone?: () => void }) {
  const celular = useModoUI() === "celular";
  const prefixo = `fin-envio-boleto:${contas.map((c) => c.id).join(",")}`;
  const [canal, setCanal] = useEstadoDaTela<Canal>(`${prefixo}:canal`, "email");
  const [para, setPara] = useEstadoDaTela(`${prefixo}:para`, "");
  const [erro, setErro] = useEstadoDaTela(`${prefixo}:erro`, "");
  const [itens, setItens] = useEstadoDaTela<Item[] | null>(`${prefixo}:itens`, null);
  const [marcados, setMarcados] = useState<string[]>([]);
  const [andamento, setAndamento] = useState<{ feitas: number; total: number } | null>(null);
  const [modeloDoc, setModeloDoc] = useState<EscolhaModeloOficial | null>(null);
  const fecharLimpo = () => {
    setCanal("email");
    setPara("");
    setErro("");
    setItens(null);
    onClose();
  };
  const guarda = useFecharComPergunta(celular && itens === null && !!para.trim(), fecharLimpo);
  const unica = contas.length === 1;
  const modeloAtivo = canal === "whatsapp" ? modeloDoc : null;
  const modeloInvalido = modeloAtivo !== null && !modeloAtivo.valido;
  const extrasModelo = modeloAtivo ? { modelo_oficial: modeloAtivo.nome, modelo_idioma: modeloAtivo.idioma, modelo_variaveis: modeloAtivo.variaveis } : {};

  const enviarIds = async (ids: string[], reenviar: boolean) => {
    setErro("");
    try {
      if (unica && !reenviar && itens === null) {
        // uma conta só: aceita um destinatário diferente; mostra o resultado no mesmo painel
        try {
          const r = await api.call(api.client.POST("/financeiro/contas-a-receber/{id}/enviar-boleto", { params: { path: { id: ids[0] } }, body: { canal, para: para.trim() || undefined, ...extrasModelo } }));
          setItens([r]);
        } catch (e) {
          if (e instanceof ApiError && e.ehProblema("boleto_ja_enviado")) {
            setItens([{ lancamento_id: ids[0], lancamento_numero: contas[0].numero, boleto_id: "", cliente: "", canal, status: "ja_enviado", para, mensagem: e.message, enviado_antes_em: null }]);
          } else setErro(msg(e));
        }
      } else {
        // em levas de 10, com o andamento na tela; uma leva que falha inteira vira erro nas contas dela
        for (let i = 0; i < ids.length; i += 10) {
          const leva = ids.slice(i, i + 10);
          setAndamento({ feitas: i, total: ids.length });
          let novos: Item[];
          try {
            novos = (await api.call(api.client.POST("/financeiro/contas-a-receber/enviar-boleto-lote", { body: { lancamento_ids: leva, canal, reenviar, ...extrasModelo } }))).itens;
          } catch (e) {
            novos = leva.map((id) => ({ lancamento_id: id, lancamento_numero: contas.find((c) => c.id === id)?.numero ?? 0, boleto_id: "", cliente: "", canal, status: "erro", para: "", mensagem: msg(e), enviado_antes_em: null }));
          }
          setItens((atual) => {
            const base = atual ?? [];
            const trocados = base.map((x) => novos.find((n) => n.lancamento_id === x.lancamento_id) ?? x);
            return [...trocados, ...novos.filter((n) => !base.some((x) => x.lancamento_id === n.lancamento_id))];
          });
        }
        setMarcados([]);
      }
      onDone?.();
    } catch (e) {
      setErro(msg(e));
    } finally {
      setAndamento(null);
    }
  };
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`fin-envio-boleto:${contas.map((c) => c.id).join(",")}`, enviarIds); // ROB-84: o duplo clique em «Enviar» não manda dois e-mails

  const tom = (s: string) => (s === "enviado" ? "ok" : s === "ja_enviado" ? "aviso" : "mau");
  const rotulo = (s: string) => (s === "enviado" ? "Enviado" : s === "ja_enviado" ? "Já enviado" : "Não enviado");
  const numeroDe = (i: Item) => i.lancamento_numero || contas.find((c) => c.id === i.lancamento_id)?.numero;
  const jaEnviados = (itens ?? []).filter((i) => i.status === "ja_enviado");

  return (
    <Modal
      open
      onClose={guarda.pedir}
      title={unica ? `Enviar boleto da conta nº ${contas[0].numero}` : `Enviar boletos (${contas.length} contas)`}
      footer={
        <>
          <button className="btn" onClick={guarda.pedir}>
            Fechar
          </button>
          {itens === null ? (
            <button className="btn primary" onClick={() => enviar(contas.map((c) => c.id), false)} disabled={enviando || modeloInvalido} aria-busy={enviando} data-testid="enviar-boleto-confirmar">
              <PaperPlaneTilt className="ic" /> Enviar
            </button>
          ) : (
            jaEnviados.length > 0 && (
              <button className="btn primary" onClick={() => enviar(marcados, true)} disabled={enviando || marcados.length === 0 || modeloInvalido} aria-busy={enviando} data-testid="enviar-boleto-reenviar">
                Reenviar marcados ({marcados.length})
              </button>
            )
          )}
        </>
      }
    >
      <div className="bol-envio">
        <span ref={guarda.ref} hidden />
        {guarda.node}
        {itens === null && (
          <>
            <p className="bol-envio-resumo">
              {canal === "email"
                ? "O cliente recebe o boleto em PDF, com a linha digitável e o Pix copia e cola (se houver) no texto do e-mail."
                : modeloAtivo
                  ? "O cliente recebe o boleto em PDF com o modelo aprovado do WhatsApp oficial, se tiver dado consentimento."
                  : "O cliente recebe a linha digitável e o Pix copia e cola por WhatsApp, se tiver dado consentimento."}
            </p>
            <div className="bol-envio-campos">
              <Field label="Enviar por">
                <Select value={canal} onChange={(e) => (setCanal(e.target.value as Canal), setModeloDoc(null))} options={[{ value: "email", label: "E-mail" }, { value: "whatsapp", label: "WhatsApp (se ativado)" }]} data-testid="enviar-boleto-canal" />
              </Field>
              {unica && (
                <Field label={canal === "email" ? "E-mail" : "Telefone"} hint={canal === "email" ? "Vazio = o e-mail do cliente. Outro endereço só se for do cadastro ou dos contatos dele" : "Vazio = o celular do cliente"} error={erro}>
                  <Input value={para} onChange={(e) => (setPara(e.target.value), setErro(""))} kind={canal === "email" ? "email" : undefined} inputMode={canal === "email" ? "email" : "tel"} placeholder={canal === "email" ? "cliente@exemplo.com.br" : "(75) 99999-0000"} data-testid="enviar-boleto-para" />
                </Field>
              )}
            </div>
            {/* desmonta ao trocar de canal: a escolha guardada no seletor não pode sobreviver ao modeloDoc limpo aqui */}
            {canal === "whatsapp" && (
              <SeletorModeloDocumento
                ativo
                somenteTexto
                sugestoes={["[cliente]", "[codigo]"]}
                dicaVariaveis="Aceita [cliente], [codigo], [valor], [vencimento] e [empresa]."
                onChange={setModeloDoc}
              />
            )}
            {!unica && erro && <p className="pix-vazio">{erro}</p>}
            {enviando && <Spinner />}
            {andamento && <p className="bol-envio-resumo" role="status" data-testid="enviar-boleto-andamento">Enviando {andamento.feitas + 1} de {andamento.total}…</p>}
          </>
        )}
        {itens !== null && (
          <>
            {andamento && <p className="bol-envio-resumo" role="status" data-testid="enviar-boleto-andamento">Enviando… {andamento.feitas} de {andamento.total} concluídos.</p>}
            <p className="bol-envio-resumo" data-testid="enviar-boleto-resumo">
              {itens.filter((i) => i.status === "enviado").length} enviado(s), {jaEnviados.length} já enviado(s), {itens.filter((i) => i.status === "erro").length} com erro.
            </p>
            <ul className="bol-envio-lista" data-testid="enviar-boleto-resultado">
              {itens.map((i) => (
                <li key={i.lancamento_id} className={tom(i.status)} data-status={i.status}>
                  {i.status === "ja_enviado" ? (
                    <label>
                      <input type="checkbox" checked={marcados.includes(i.lancamento_id)} onChange={(e) => setMarcados(e.target.checked ? [...marcados, i.lancamento_id] : marcados.filter((x) => x !== i.lancamento_id))} aria-label={`Reenviar a conta ${numeroDe(i)}`} />
                      <b>Conta {numeroDe(i)}</b>
                    </label>
                  ) : (
                    <b>Conta {numeroDe(i)}</b>
                  )}
                  <span>
                    {rotulo(i.status)}
                    {i.cliente ? ` · ${i.cliente}` : ""}
                  </span>
                  <small>{i.mensagem}</small>
                </li>
              ))}
            </ul>
            {erro && <p className="pix-vazio">{erro}</p>}
          </>
        )}
      </div>
    </Modal>
  );
}
