import { CheckCircle, CircleNotch, Clipboard, LockKey, Warning, WifiSlash } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { abaDeSuporte } from "../armazenamento";
import { session } from "../session";
import { Modal, Sheet } from "../../ui/ui";
import { copiarTexto } from "../copiar";
import { novoId } from "../id";
import { useModoUI } from "../../shell/modo-ui";
import { capturaMascarada } from "./captura";
import { guardarRelato, type Relato } from "./fila-relatos";
import { codigoDoEvento } from "./relato-contexto";
import { abrirChamado } from "./chamado";
import "./relato.css";

export default function ReportarProblema({ erroId, onClose }: { erroId?: string; onClose: () => void }) {
  const toque = useModoUI() !== "desktop";
  const Dialogo = toque ? Sheet : Modal;
  const [captura] = useState(capturaMascarada);
  const [incluir, setIncluir] = useState(!!captura);
  const [texto, setTexto] = useState("");
  const [validar, setValidar] = useState(false);
  const [online, setOnline] = useState(() => navigator.onLine);
  const [estado, setEstado] = useState<"editando" | "enviando" | "falhou" | "enviado" | "guardado">("editando");
  const [copiado, setCopiado] = useState(false);
  const campo = useRef<HTMLTextAreaElement>(null);
  const ocupado = useRef(false);
  const tentativa = useRef<Relato>(null);
  const enviando = estado === "enviando";
  // SUP-02: a aba de suporte não grava na fila do aparelho de quem atende; sem internet, o relato só sai quando ela voltar
  const semGuardar = !online && abaDeSuporte();
  const invalido = validar && !texto.trim();

  useEffect(() => {
    const atualizar = () => setOnline(navigator.onLine);
    window.addEventListener("online", atualizar);
    window.addEventListener("offline", atualizar);
    return () => {
      window.removeEventListener("online", atualizar);
      window.removeEventListener("offline", atualizar);
    };
  }, []);

  async function enviar() {
    if (ocupado.current) return;
    const mensagem = texto.trim();
    if (!mensagem) {
      setValidar(true);
      campo.current?.focus();
      return;
    }
    if (semGuardar) return;
    ocupado.current = true;
    setEstado("enviando");
    try {
      const sdk = await import("./sentry");
      const anexo = incluir ? captura : undefined;
      const anterior = tentativa.current;
      const relato = anterior?.mensagem === mensagem && anterior.captura === anexo ? anterior : {
        id: novoId().replaceAll("-", ""),
        mensagem, erroId, captura: anexo,
        tags: sdk.idsDaSessao(session.token),
      };
      tentativa.current = relato;
      if (navigator.onLine) {
        try {
          const { enviarRelato } = await import("./enviar-relato");
          await enviarRelato(relato);
          void abrirChamado(relato.id, mensagem);
          setEstado("enviado");
          return;
        } catch (erro) {
          if (navigator.onLine) throw erro;
        }
      }
      if (!(await guardarRelato(relato))) throw new Error("Falha ao salvar o relato");
      setEstado("guardado");
    } catch {
      setEstado("falhou");
    } finally {
      ocupado.current = false;
    }
  }

  const fechar = () => { if (!ocupado.current) onClose(); };
  const concluido = estado === "enviado" || estado === "guardado";
  const codigo = tentativa.current ? codigoDoEvento("R", tentativa.current.id) : "";
  return (
    <Dialogo open title="Reportar problema" onClose={fechar} footer={concluido
      ? <button className="btn primary" onClick={fechar}>Fechar</button>
      : <>
        {!toque && <span className="relato-atalho"><kbd className="kbd">Ctrl</kbd> + <kbd className="kbd">Enter</kbd> envia</span>}
        <button className="btn" disabled={enviando} onClick={fechar}>Cancelar</button>
        <button className="btn primary" type="submit" form="form-relato" disabled={enviando || semGuardar}>
          {enviando && <CircleNotch className="ic relato-enviando" aria-hidden />}
          {enviando ? "Enviando…" : !online && !semGuardar ? "Salvar e enviar depois" : estado === "falhou" ? "Tentar novamente" : "Enviar"}
        </button>
      </>}>
      {concluido ? (
        <div className="relato-confirmacao" role="status">
          <span className="relato-ok"><CheckCircle size={28} aria-hidden /></span>
          <h2>{estado === "enviado" ? "Relato recebido" : "Relato salvo neste aparelho"}</h2>
          <p>{estado === "enviado" ? "A equipe fará a análise, e o problema entra na fila de correção." : "O relato será enviado automaticamente quando a conexão for restabelecida."}</p>
          {estado === "enviado" && <>
            <div className="relato-protocolo">Código do relato <strong className="mono">{codigo}</strong>
              <button className="btn" onClick={async () => {
                setCopiado(await copiarTexto(codigo));
              }}><Clipboard className="ic" />{copiado ? "Copiado" : "Copiar"}</button>
            </div>
            <small>Ao contatar o suporte, informe este código.</small>
          </>}
        </div>
      ) : (
        <form className="relato-form" id="form-relato" noValidate aria-busy={enviando}
          onSubmit={(e) => { e.preventDefault(); void enviar(); }}
          onKeyDown={(e) => {
            if (!toque && e.ctrlKey && e.key === "Enter") { e.preventDefault(); void enviar(); }
          }}>
          <p className="relato-intro">São enviados a descrição, a versão do sistema e os códigos internos da empresa, da loja e do usuário. Se marcada, a captura mascarada também é enviada.</p>
          {erroId && <div className="relato-nota relato-vinculo"><Warning className="ic" />
            <span>Vinculado ao erro <span className="mono">{codigoDoEvento("E", erroId)}</span>, já registrado. Informe o que estava sendo feito.</span>
          </div>}
          {!online && <div className="relato-nota relato-vinculo" role="status"><WifiSlash className="ic" />
            <span><b>Sem conexão com a internet.</b> {semGuardar
              ? "No acesso de suporte o relato não é salvo neste aparelho. O texto permanece na tela: envie quando a conexão for restabelecida."
              : "O relato é salvo neste aparelho e enviado automaticamente quando a conexão for restabelecida."}</span>
          </div>}
          {estado === "falhou" && <div className="relato-nota relato-falha" role="alert"><Warning className="ic" />
            <span><b>Não foi possível {online || semGuardar ? "enviar agora" : "salvar neste aparelho"}.</b> O seu texto foi mantido. Tente novamente em instantes.</span>
          </div>}
          <label className="relato-campo">
            <span>Descrição do problema <span className="relato-obrigatorio" aria-hidden>*</span></span>
            <textarea ref={campo} value={texto} onChange={(e) => setTexto(e.target.value)} required maxLength={1000}
              aria-invalid={invalido} aria-describedby="relato-requisito"
              disabled={enviando} placeholder="Ex.: ao gerar a venda, a tela ficou carregando e não terminou." />
            <span className="relato-contagem">
              <span id="relato-requisito" role={invalido ? "alert" : undefined} className={invalido ? "relato-obrigatorio" : undefined}>
                {invalido ? "Descreva o problema para enviar." : "Obrigatório."}
              </span>
              <span>{texto.length} / 1.000</span>
            </span>
          </label>
          {!!captura && <label className="relato-checkbox">
            <input type="checkbox" checked={incluir} disabled={enviando} onChange={(e) => setIncluir(e.target.checked)} />
            <span>Incluir uma captura desta tela
              <small>Textos, números e campos aparecem cobertos, como na miniatura. Ninguém vê valores, nomes nem documentos.</small>
            </span>
          </label>}
          {incluir && <img className="relato-miniatura" src={`data:image/png;base64,${captura}`} alt="Miniatura da captura, com textos cobertos" />}
          <div className="relato-nota relato-privacidade"><LockKey className="ic" />
            <span><b>O relato não inclui o endereço da página nem o histórico de navegação.</b> Seu nome e seu e-mail não são preenchidos automaticamente. Evite incluir dados pessoais na descrição.</span>
          </div>
        </form>
      )}
    </Dialogo>
  );
}
