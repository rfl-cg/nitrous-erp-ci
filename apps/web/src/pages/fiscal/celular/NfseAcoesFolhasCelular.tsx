// Folhas de ações da NFS-e no celular (CEL-15B): cancelar, substituir e enviar por e-mail.
// Dados digitados e erros sobrevivem à rotação (`useEstadoDaTela`, limpos ao salvar/fechar),
// folhas preenchidas perguntam antes de descartar (`useFecharComPergunta`),
// e o cancelamento irreversível usa guarda de 500 ms (`useEsperaDoToque`).
import { msgErroSimples } from "../../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../../lib/estado-da-tela";
import { api } from "../../../lib/session";
import { emailValido, extrairEmail } from "../../../lib/validacao";
import { Folha } from "../../../ui/celular/Folha";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { Button, Field, Input, Select, useToast } from "../../../ui/ui";
import { useEsperaDoToque } from "../../../ui/useEsperaDoToque";
import { fraseAmbiente } from "../comum";
import { MOTIVOS_CANCELAMENTO, MOTIVOS_SUBSTITUICAO } from "../nfse/comum";
import { TravaDeEnvio } from "./comum-15b";
import "./cel-15b.css";

const MOTIVO_EMAIL = "Digite só o endereço, como nome@empresa.com.br";

export type AcoesFolhasCelularProps = {
  cancelando: { id: string; numero: number; ambiente?: number } | null;
  motivo: string;
  setMotivo: (v: string) => void;
  justificativa: string;
  setJustificativa: (v: string) => void;
  erroCanc: string;
  fecharCancelamento: () => void;
  confirmarCancelamento: () => Promise<void>;
  enviandoCanc: boolean;

  substituindo: { id: string; numero: string | number } | null;
  motivoSubst: string;
  setMotivoSubst: (v: string) => void;
  justificativaSubst: string;
  setJustificativaSubst: (v: string) => void;
  erroSubst: string;
  fecharSubstituicao: () => void;
  confirmarSubstituicao: () => Promise<void>;
  enviandoSubst: boolean;

  emailando: { id: string; numero: number; padrao?: string } | null;
  fecharEmail: () => void;
  onEmailFeito: (id: string) => void;
};

function FolhaCancelar({
  cancelando, motivo, setMotivo, justificativa, setJustificativa, erroCanc, fechar, confirmar, enviando,
}: {
  cancelando: { id: string; numero: number; ambiente?: number };
  motivo: string;
  setMotivo: (v: string) => void;
  justificativa: string;
  setJustificativa: (v: string) => void;
  erroCanc: string;
  fechar: () => void;
  confirmar: () => Promise<void>;
  enviando: boolean;
}) {
  const tam = justificativa.trim().length;
  const sujo = tam > 0 || motivo !== "2";
  const pergunta = useFecharComPergunta(sujo && !enviando, fechar);
  const pedirFechar = () => {
    if (!enviando) pergunta.pedir();
  };
  const travado = useEsperaDoToque(`nfse-cancelar:${cancelando.id}`);
  return (
    <>
      <Folha
        aberta
        titulo={`Cancelar a NFS-e nº ${cancelando.numero}`}
        onFechar={pedirFechar}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" disabled={enviando} onClick={pedirFechar}>
              Voltar
            </Button>
            <Button
              type="button"
              className="cel-bt danger alto"
              carregando={enviando}
              disabled={enviando || tam < 15 || tam > 255}
              aria-disabled={travado || undefined}
              onClick={() => {
                if (!travado) void confirmar();
              }}
              data-testid="confirmar-cancelamento"
            >
              Cancelar a NFS-e
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <TravaDeEnvio enviando={enviando} />
          <p className="f15b-mudo" data-testid="ambiente-cancelamento">{fraseAmbiente(cancelando.ambiente)} O cancelamento é enviado à Sefin Nacional e não pode ser desfeito.</p>
          {erroCanc && <p className="f15b-erro" role="alert">{erroCanc}</p>}
          <Field label="Motivo" req>
            <Select value={motivo} onChange={(e) => setMotivo(e.target.value)} options={MOTIVOS_CANCELAMENTO} aria-label="Motivo do cancelamento" />
          </Field>
          <Field label="Justificativa" req hint={`${tam}/255 · mínimo de 15 caracteres`}>
            <textarea rows={3} value={justificativa} maxLength={255} onChange={(e) => setJustificativa(e.target.value)} aria-label="Justificativa do cancelamento" />
          </Field>
        </div>
      </Folha>
      {pergunta.node}
    </>
  );
}

function FolhaSubstituir({
  substituindo, motivoSubst, setMotivoSubst, justificativaSubst, setJustificativaSubst, erroSubst, fechar, confirmar, enviando,
}: {
  substituindo: { id: string; numero: string | number };
  motivoSubst: string;
  setMotivoSubst: (v: string) => void;
  justificativaSubst: string;
  setJustificativaSubst: (v: string) => void;
  erroSubst: string;
  fechar: () => void;
  confirmar: () => Promise<void>;
  enviando: boolean;
}) {
  const tamSubst = justificativaSubst.trim().length;
  const substOk = motivoSubst !== "" && tamSubst <= 255 && (tamSubst >= 15 || (tamSubst === 0 && motivoSubst !== "99"));
  const sujo = motivoSubst !== "" || tamSubst > 0;
  const pergunta = useFecharComPergunta(sujo && !enviando, fechar);
  const pedirFechar = () => {
    if (!enviando) pergunta.pedir();
  };
  return (
    <>
      <Folha
        aberta
        titulo={`Substituir a NFS-e nº ${substituindo.numero}`}
        onFechar={pedirFechar}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" disabled={enviando} onClick={pedirFechar}>
              Voltar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              carregando={enviando}
              disabled={enviando || !substOk}
              onClick={() => void confirmar()}
              data-testid="confirmar-substituicao"
            >
              Criar a substituta
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <TravaDeEnvio enviando={enviando} />
          <p className="f15b-mudo">Um rascunho é criado com os dados desta nota. Corrija e emita: ao autorizar a nova, a Sefin cancela esta. Nada é enviado agora.</p>
          <p className="f15b-mudo" data-testid="substituicao-mes">
            Nos relatórios e no fechamento, esta nota é removida das somas do mês de emissão e a substituta é incluída no mês da nova emissão, com a mesma competência.
          </p>
          {erroSubst && <p className="f15b-erro" role="alert">{erroSubst}</p>}
          <Field label="Motivo" req>
            <Select value={motivoSubst} onChange={(e) => setMotivoSubst(e.target.value)} placeholder="Selecione" options={MOTIVOS_SUBSTITUICAO} aria-label="Motivo da substituição" data-testid="motivo-substituicao" />
          </Field>
          <Field label="Justificativa" req={motivoSubst === "99"} hint={`${tamSubst}/255 · ${motivoSubst === "99" ? "mínimo de 15 caracteres" : "opcional; se preencher, mínimo de 15"}`}>
            <textarea rows={3} value={justificativaSubst} maxLength={255} onChange={(e) => setJustificativaSubst(e.target.value)} aria-label="Justificativa da substituição" />
          </Field>
        </div>
      </Folha>
      {pergunta.node}
    </>
  );
}

type EmailEstado = { para: string | null; msg: string; xml: boolean; pdf: boolean; erro: string };
const EMAIL_VAZIO: EmailEstado = { para: null, msg: "", xml: true, pdf: true, erro: "" };

function FolhaEmailNfse({ nota, onClose, onFeito }: { nota: { id: string; numero: number; padrao?: string }; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const chave = `nfse-email:${nota.id}`;
  const [st, setSt] = useEstadoDaTela<EmailEstado>(chave, EMAIL_VAZIO);
  const limpar = () => setSt(EMAIL_VAZIO);
  const fechar = () => {
    limpar();
    onClose();
  };
  const valor = st.para ?? extrairEmail(nota.padrao);
  const invalido = valor.trim() !== "" && !emailValido(valor);
  const sujo = (st.para !== null && st.para !== extrairEmail(nota.padrao)) || st.msg.trim() !== "";
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`${chave}:enviar`, async () => {
    setSt((a) => ({ ...a, erro: "" }));
    try {
      const e = await api.call(
        api.client.POST("/fiscal/nfse/{id}/email", {
          params: { path: { id: nota.id } },
          body: { para: valor.trim(), mensagem: st.msg || undefined, anexar_xml: st.xml, anexar_pdf: st.pdf },
        }),
      );
      toast(e.status === "enviado" ? `E-mail enviado para ${e.destino}` : `O e-mail não foi enviado: ${e.erro}`, e.status === "enviado" ? undefined : "erro");
      onFeito();
      if (e.status === "enviado") fechar();
    } catch (err) {
      const m = msgErroSimples(err, "Não foi possível enviar o e-mail agora.");
      setSt((a) => ({ ...a, erro: m }));
      toast(m, "erro"); // o aviso aparece mesmo que a folha já tenha saído (aparelho girado)
    }
  });
  const pergunta = useFecharComPergunta(sujo && !enviando, fechar);
  const pedirFechar = () => {
    if (!enviando) pergunta.pedir();
  };

  return (
    <>
      <Folha
        aberta
        titulo={`Enviar a NFS-e nº ${nota.numero} por e-mail`}
        onFechar={pedirFechar}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" disabled={enviando} onClick={pedirFechar}>
              Voltar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              carregando={enviando}
              disabled={enviando || !emailValido(valor)}
              onClick={() => void enviar()}
              data-testid="enviar-email-nota"
            >
              Enviar
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <TravaDeEnvio enviando={enviando} />
          <Field label="Para" req error={st.erro || (invalido ? MOTIVO_EMAIL : "")} errorId="email-para-motivo">
            <Input kind="email" type="email" value={valor} onChange={(e) => setSt((a) => ({ ...a, para: e.target.value, erro: "" }))} aria-label="E-mail do destinatário" data-testid="email-para" />
          </Field>
          <Field label="Mensagem" hint="O link da consulta pública é acrescentado ao texto.">
            <textarea rows={3} value={st.msg} onChange={(e) => setSt((a) => ({ ...a, msg: e.target.value }))} aria-label="Mensagem" />
          </Field>
          <label className="f15b-check">
            <input type="checkbox" checked={st.xml} onChange={(e) => setSt((a) => ({ ...a, xml: e.target.checked }))} />
            <span>Anexar o XML da nota</span>
          </label>
          <label className="f15b-check">
            <input type="checkbox" checked={st.pdf} onChange={(e) => setSt((a) => ({ ...a, pdf: e.target.checked }))} />
            <span>Anexar o PDF do DANFSe</span>
          </label>
        </div>
      </Folha>
      {pergunta.node}
    </>
  );
}

export default function NfseAcoesFolhasCelular(p: AcoesFolhasCelularProps) {
  return (
    <>
      {p.cancelando && (
        <FolhaCancelar
          cancelando={p.cancelando}
          motivo={p.motivo}
          setMotivo={p.setMotivo}
          justificativa={p.justificativa}
          setJustificativa={p.setJustificativa}
          erroCanc={p.erroCanc}
          fechar={p.fecharCancelamento}
          confirmar={p.confirmarCancelamento}
          enviando={p.enviandoCanc}
        />
      )}
      {p.substituindo && (
        <FolhaSubstituir
          substituindo={p.substituindo}
          motivoSubst={p.motivoSubst}
          setMotivoSubst={p.setMotivoSubst}
          justificativaSubst={p.justificativaSubst}
          setJustificativaSubst={p.setJustificativaSubst}
          erroSubst={p.erroSubst}
          fechar={p.fecharSubstituicao}
          confirmar={p.confirmarSubstituicao}
          enviando={p.enviandoSubst}
        />
      )}
      {p.emailando && (
        <FolhaEmailNfse
          nota={p.emailando}
          onClose={p.fecharEmail}
          onFeito={() => p.onEmailFeito(p.emailando!.id)}
        />
      )}
    </>
  );
}
