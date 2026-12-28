import { ShieldCheck } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { Schemas } from "@nitrous/api-client";
import { useState } from "react";
import { duasEtapas } from "../lib/duas-etapas";
import { dataHoraBR } from "../lib/format";
import { Aviso, CampoCodigo, ListaCodigos, mensagemDoCodigo, Passos, QrEChave } from "../ui/DuasEtapasPartes";
import { celular } from "../lib/celular";
import { esperaDe, mensagemCodigo, ReenvioCodigo, textoEnvio, useContagem } from "../ui/CodigoPartes";
import { Button, Modal, Motivo, Spinner, useToast } from "../ui/ui";

type Config = Awaited<ReturnType<typeof duasEtapas.iniciar>>;
type Vista = "inicio" | "qr" | "confirmar" | "codigos" | "desligar" | "novos" | "codigo-ligar" | "codigo-desligar";

/** Janela «Verificação em duas etapas» do menu da conta (YT-04): ver o estado, ligar em três passos, gerar novos códigos e desligar. */
export default function DuasEtapasModal({ open, onClose, onCelular }: { open: boolean; onClose: () => void; onCelular?: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const estado = useQuery({ queryKey: ["2fa-estado"], queryFn: duasEtapas.estado, enabled: open, retry: false, staleTime: 0 });
  const [vista, setVista] = useState<Vista>("inicio");
  const [config, setConfig] = useState<Config | null>(null);
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [codigos, setCodigos] = useState<string[]>([]);
  const [guardei, setGuardei] = useState(false);
  const [recuperacao, setRecuperacao] = useState(false);
  const [busy, setBusy] = useState(false);
  const [soCodigos, setSoCodigos] = useState(false); // «Gerar novos códigos»: mostra só os códigos, sem os três passos
  const [codigoEnviado, setCodigoEnviado] = useState(false);
  const [codigoOnde, setCodigoOnde] = useState("");
  const [restante, iniciarContagem] = useContagem();

  const fechar = () => {
    setVista("inicio");
    setConfig(null);
    setCodigo("");
    setErro("");
    setCodigos([]);
    setGuardei(false);
    setRecuperacao(false);
    setSoCodigos(false);
    setCodigoEnviado(false);
    onClose();
  };
  const ir = (v: Vista) => {
    setCodigoEnviado(false);
    setVista(v);
    setCodigo("");
    setErro("");
    setRecuperacao(false);
  };
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["2fa-estado"] });
    qc.invalidateQueries({ queryKey: ["me"] });
  };
  const rodar = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setErro("");
    try {
      await fn();
    } catch (e) {
      setErro(mensagemDoCodigo(e));
      setCodigo("");
    } finally {
      setBusy(false);
    }
  };

  const comecar = () =>
    rodar(async () => {
      setConfig(await duasEtapas.iniciar());
      ir("qr");
    });
  const confirmar = (c = codigo) =>
    rodar(async () => {
      setCodigos((await duasEtapas.ativar(c)).codigos);
      setSoCodigos(false);
      setGuardei(false);
      ir("codigos");
      atualizar();
    });
  const desligar = (c = codigo) =>
    rodar(async () => {
      await duasEtapas.desligar(c);
      atualizar();
      fechar();
      toast("Verificação em duas etapas desativada");
    });
  const gerarNovos = (c = codigo) =>
    rodar(async () => {
      setCodigos((await duasEtapas.novosCodigos(c)).codigos);
      setSoCodigos(true);
      setGuardei(false);
      ir("codigos");
      atualizar();
    });

  const enviarCodigo = () =>
    rodar(async () => {
      try {
        const r = await celular.codigoEnviar();
        setCodigoEnviado(true);
        setCodigoOnde(textoEnvio(r));
        iniciarContagem(r.reenvio_em);
      } catch (x) {
        const w = esperaDe(x);
        if (w) iniciarContagem(w);
        throw new Error(mensagemCodigo(x));
      }
    });
  const confirmarCodigo = (ligar: boolean, c = codigo) =>
    rodar(async () => {
      try {
        await (ligar ? celular.codigoLigar(c) : celular.codigoDesligar(c));
      } catch (x) {
        throw new Error(mensagemCodigo(x));
      }
      atualizar();
      qc.invalidateQueries({ queryKey: ["celular-estado"] });
      fechar();
      toast(ligar ? "Código enviado ativado" : "Código enviado desativado");
    });

  const e = estado.data;
  const ligada = e?.ativada === true;
  const titulo = vista === "codigo-ligar" ? "Receber código por WhatsApp ou e-mail" : vista === "codigo-desligar" ? "Desativar o código enviado" : vista === "desligar" ? "Desativar a verificação em duas etapas?" : vista === "novos" ? "Gerar novos códigos de recuperação" : ["qr", "confirmar", "codigos"].includes(vista) && !soCodigos ? "Ativar a verificação em duas etapas" : "Verificação em duas etapas";

  let corpo: React.ReactNode;
  let rodape: React.ReactNode;
  if (estado.isPending) {
    corpo = <Spinner />;
  } else if (estado.error || !e) {
    corpo = <p role="alert">Não foi possível carregar a verificação em duas etapas. Tente novamente.</p>;
    rodape = <button className="btn" onClick={fechar}>Fechar</button>;
  } else if (vista === "qr" && config) {
    corpo = (
      <>
        <Passos n={1} />
        <QrEChave config={config} />
      </>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={fechar}>Cancelar</button>
        <button className="btn primary" onClick={() => ir("confirmar")} data-testid="dfa-continuar">Continuar</button>
      </>
    );
  } else if (vista === "confirmar") {
    corpo = (
      <>
        <Passos n={2} />
        <p className="dfa-texto">Digite o código exibido no aplicativo. Ele é renovado a cada 30 segundos.</p>
        <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} erro={erro} onCompleto={confirmar} desabilitado={busy} />
      </>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={() => ir("qr")}>Voltar</button>
        <span style={{ flex: 1 }} />
        <Button className="primary" carregando={busy} disabled={codigo.length !== 6} onClick={() => confirmar()} data-testid="dfa-confirmar">Confirmar</Button>
      </>
    );
  } else if (vista === "codigos") {
    corpo = (
      <>
        {!soCodigos && <Passos n={3} />}
        <ListaCodigos codigos={codigos} guardei={guardei} onGuardei={setGuardei} />
      </>
    );
    rodape = (
      <button
        className="btn primary"
        disabled={!guardei}
        title={guardei ? undefined : "Confirme que salvou os códigos"}
        onClick={() => {
          fechar();
          toast(soCodigos ? "Novos códigos de recuperação gerados" : "Verificação em duas etapas ativada");
        }}
        data-testid="dfa-concluir"
      >
        Concluir
      </button>
    );
  } else if (vista === "desligar" || vista === "novos") {
    const desl = vista === "desligar";
    corpo = (
      <>
        <p className="dfa-texto">
          {desl
            ? "Para desativar, confirme com um código do aplicativo ou um código de recuperação. Depois disso, o acesso volta a exigir apenas a senha."
            : "Para gerar novos códigos, confirme com um código do aplicativo ou um código de recuperação. Os códigos antigos deixam de ser válidos."}
        </p>
        <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} erro={erro} recuperacao={recuperacao} desabilitado={busy} dica={desl ? "Os códigos de recuperação restantes deixam de ser válidos." : undefined} onCompleto={desl ? desligar : gerarNovos} />
        <button type="button" className="dfa-link" onClick={() => (setRecuperacao(!recuperacao), setCodigo(""), setErro(""))}>
          {recuperacao ? "Usar o aplicativo autenticador" : "Usar um código de recuperação"}
        </button>
      </>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={() => ir("inicio")}>Cancelar</button>
        <Button className={desl ? "danger" : "primary"} carregando={busy} disabled={recuperacao ? codigo.length !== 9 : codigo.length !== 6} onClick={() => (desl ? desligar() : gerarNovos())} data-testid="dfa-acao">
          {desl ? "Desativar a verificação" : "Gerar novos códigos"}
        </Button>
      </>
    );
  } else if (vista === "codigo-ligar" || vista === "codigo-desligar") {
    const lig = vista === "codigo-ligar";
    corpo = (
      <>
        {lig && (
          <Aviso tipo="warn">
            <b>O aplicativo autenticador é a opção recomendada.</b> O WhatsApp e o e-mail podem ser interceptados ou clonados (por exemplo, em caso de troca indevida do chip). Administradores e contadores devem usar o aplicativo.
          </Aviso>
        )}
        {!codigoEnviado ? (
          <p className="dfa-texto">{lig ? "Um código será enviado pelo canal selecionado (WhatsApp ou e-mail) para ativar a opção." : "Um código será enviado pelo canal selecionado (WhatsApp ou e-mail) para desativar a opção."}</p>
        ) : (
          <>
            <p className="dfa-texto" data-testid="dfa-codigo-onde">{codigoOnde} O código é válido por 10 minutos.</p>
            <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} erro={erro} desabilitado={busy} onCompleto={(c) => confirmarCodigo(lig, c)} />
            <ReenvioCodigo restante={restante} ocupado={busy} onReenviar={enviarCodigo} />
          </>
        )}
        {!codigoEnviado && erro && <Aviso tipo="dan">{erro}</Aviso>}
      </>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={() => ir("inicio")}>Cancelar</button>
        {!codigoEnviado ? (
          <Button className="primary" carregando={busy} onClick={enviarCodigo} data-testid="dfa-codigo-enviar">Enviar código</Button>
        ) : (
          <Button className={lig ? "primary" : "danger"} carregando={busy} disabled={codigo.length !== 6} onClick={() => confirmarCodigo(lig)} data-testid="dfa-codigo-confirmar">{lig ? "Ativar" : "Desativar"}</Button>
        )}
      </>
    );
  } else if (!ligada) {
    corpo = (
      <>
        <div className="dfa-status">
          <span className="wi"><ShieldCheck className="ic lg" /></span>
          <div>
            <b>Desativada</b>
            <p>Atualmente o acesso exige apenas a senha. Com a verificação ativada, é exigido também um código do aplicativo autenticador do seu celular, o que impede o acesso de quem descobrir a senha.</p>
          </div>
        </div>
        {erro && <Aviso tipo="dan">{erro}</Aviso>}
        <Aviso>Aplica-se ao acesso ao Nitrous e à conexão de agentes de IA pelo OAuth do MCP. As chaves de API não são afetadas.</Aviso>
        <CartaoCodigo e={e} onLigar={() => ir("codigo-ligar")} onDesligar={() => ir("codigo-desligar")} onCelular={onCelular ? () => (fechar(), onCelular()) : undefined} />
      </>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={fechar}>Agora não</button>
        <Button className="primary" carregando={busy} onClick={comecar} data-testid="dfa-ligar">Ativar a verificação</Button>
      </>
    );
  } else {
    corpo = (
      <>
        <div className="dfa-status">
          <span className="wi on"><ShieldCheck className="ic lg" /></span>
          <div>
            <b>Ativada</b>
            <p>No acesso, são exigidos a senha e o código do aplicativo autenticador.</p>
          </div>
        </div>
        <dl className="dfa-dl">
          <dt>Ativada em</dt>
          <dd>{e.ativada_em ? dataHoraBR(e.ativada_em) : "—"}</dd>
          <dt>Método</dt>
          <dd>Aplicativo autenticador</dd>
          <dt>Códigos de recuperação</dt>
          <dd><b data-testid="dfa-restantes">{e.codigos_restantes} de {e.codigos_total}</b> sem uso</dd>
          <dt>Outros usos</dt>
          <dd>Ao conectar agentes pelo OAuth do MCP</dd>
        </dl>
        {e.exigida_pelo_grupo && (
          <Aviso>
            O seu grupo <b>{e.grupo}</b> exige a verificação em duas etapas. Para desativar, fale com o administrador da empresa.
          </Aviso>
        )}
        <CartaoCodigo e={e} onLigar={() => ir("codigo-ligar")} onDesligar={() => ir("codigo-desligar")} onCelular={onCelular ? () => (fechar(), onCelular()) : undefined} />
      </>
    );
    rodape = (
      <>
        <button className="btn" onClick={() => ir("novos")} data-testid="dfa-novos">Gerar novos códigos</button>
        <span style={{ flex: 1 }} />
        <button className="btn danger" disabled={e.exigida_pelo_grupo} title={e.exigida_pelo_grupo ? `O grupo ${e.grupo} exige a verificação` : undefined} aria-describedby={e.exigida_pelo_grupo ? "dfa-desligar-motivo" : undefined} onClick={() => ir("desligar")} data-testid="dfa-desligar">Desativar</button>
        {e.exigida_pelo_grupo && <Motivo id="dfa-desligar-motivo">{`O grupo ${e.grupo} exige a verificação`}</Motivo>}
      </>
    );
  }

  return (
    <Modal open={open} onClose={fechar} title={titulo} wide={["qr", "confirmar", "codigos"].includes(vista)} footer={rodape}>
      <div style={{ display: "grid", gap: 14 }} data-testid="dfa-modal">{corpo}</div>
    </Modal>
  );
}

/** Cartão «Código por WhatsApp ou e-mail» da janela: alternativa ao aplicativo (que continua o recomendado). */
function CartaoCodigo({ e, onLigar, onDesligar, onCelular }: { e: Schemas["DuasEtapasEstado"]; onLigar: () => void; onDesligar: () => void; onCelular?: () => void }) {
  const semDestino = e.canal === "whatsapp" && !e.celular_verificado;
  return (
    <div className="whatsapp-card" data-testid="dfa-codigo-cartao">
      <h4>
        Código por WhatsApp ou e-mail
        <span className={`whatsapp-tag ${e.codigo_ativo ? "" : "neutro"}`} data-testid="dfa-codigo-estado">{e.codigo_ativo ? "Ativado" : "Desativado"}</span>
      </h4>
      <p>Receba o código da verificação por WhatsApp ou por e-mail, conforme selecionado em «Celular e códigos». É uma alternativa; o aplicativo autenticador é mais seguro e continua recomendado, principalmente para administradores e contadores.</p>
      {e.grupo_privilegiado && !e.ativada && !e.exigida_pelo_grupo && <p data-testid="dfa-codigo-aviso"><b>Recomendamos o aplicativo autenticador:</b> o seu grupo tem permissões de administração ou de contador, e códigos por WhatsApp ou e-mail são mais fáceis de interceptar.</p>}
      {e.ativada && !e.codigo_ativo && <p>Com o aplicativo autenticador ativado, ele é o seu segundo fator.</p>}
      {e.exigida_pelo_grupo && !e.ativada && <p><b>O seu grupo {e.grupo} exige o aplicativo autenticador:</b> o código enviado não pode ser o único segundo fator.</p>}
      {e.codigo_ativo ? (
        <div><button className="btn" onClick={onDesligar} data-testid="dfa-codigo-desligar">Desativar o código enviado</button></div>
      ) : semDestino ? (
        onCelular && <div><button className="btn" onClick={onCelular} data-testid="dfa-codigo-celular">Selecionar o canal dos códigos</button></div>
      ) : (
        <div><button className="btn" disabled={e.exigida_pelo_grupo || e.ativada} onClick={onLigar} data-testid="dfa-codigo-ligar">Receber código por {e.canal === "whatsapp" ? "WhatsApp" : "e-mail"}</button></div>
      )}
    </div>
  );
}
