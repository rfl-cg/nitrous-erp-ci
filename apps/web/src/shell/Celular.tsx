import { DeviceMobile } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { celular } from "../lib/celular";
import { dataHoraBR } from "../lib/format";
import { Aviso, CampoCodigo } from "../ui/DuasEtapasPartes";
import { esperaDe, mensagemCodigo, ReenvioCodigo, useContagem } from "../ui/CodigoPartes";
import { Button, Field, Input, Modal, Spinner, Switch, useToast } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
import { MemoriaCartao } from "./MemoriaCartao";
import { TelegramCartao } from "./TelegramCartao";

type Vista = "inicio" | "numero" | "codigo" | "remover";

/**
 * Janela «Celular e códigos» do menu da conta: escolher o canal dos códigos (WhatsApp ou e-mail; o e-mail vale sempre e é a reserva se o
 * WhatsApp falhar) e cadastrar, confirmar, trocar e remover o celular que recebe os códigos por WhatsApp.
 */
export default function CelularModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const estado = useQuery({ queryKey: ["celular-estado"], queryFn: celular.estado, enabled: open, retry: false, staleTime: 0 });
  const [vista, setVista] = useState<Vista>("inicio");
  const [numero, setNumero] = useState("");
  const [senha, setSenha] = useState("");
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [restante, iniciar] = useContagem();

  const e = estado.data;
  // pendente (número cadastrado, ainda sem confirmar) e vista "inicio": abre direto no código
  const pendente = !!e?.cadastrado && !e.verificado;
  const atual: Vista = vista === "inicio" ? (pendente ? "codigo" : "inicio") : vista;

  const fechar = () => {
    setVista("inicio");
    setNumero("");
    setSenha("");
    setCodigo("");
    setErro("");
    onClose();
  };
  const ir = (v: Vista) => {
    setVista(v);
    setCodigo("");
    setSenha("");
    setErro("");
  };
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["celular-estado"] });
    qc.invalidateQueries({ queryKey: ["2fa-estado"] });
  };
  const rodar = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setErro("");
    try {
      await fn();
    } catch (x) {
      setErro(mensagemCodigo(x));
      iniciarSeEspera(x);
      setCodigo("");
    } finally {
      setBusy(false);
    }
  };
  const iniciarSeEspera = (x: unknown) => {
    const s = esperaDe(x);
    if (s) iniciar(s);
  };

  const enviarNumero = () =>
    rodar(async () => {
      const r = await celular.definir(numero, senha);
      iniciar(r.reenvio_em);
      atualizar();
      ir("codigo");
    });
  const reenviar = () =>
    rodar(async () => {
      const r = await celular.reenviar();
      iniciar(r.reenvio_em);
      toast("Novo código enviado");
    });
  const confirmar = (c = codigo) =>
    rodar(async () => {
      await celular.verificar(c);
      atualizar();
      setVista("inicio");
      toast("Celular confirmado");
    });
  const escolherCanal = (canal: "whatsapp" | "email") =>
    rodar(async () => {
      await celular.canal(canal);
      atualizar();
      toast(canal === "whatsapp" ? "Os códigos serão enviados por WhatsApp" : "Os códigos serão enviados por e-mail");
    });
  const ligarAtendente = (ligado: boolean) =>
    rodar(async () => {
      await celular.atendente(ligado);
      atualizar();
      toast(ligado ? "Você já pode conversar com o Assistente pelo WhatsApp" : "Assistente pelo WhatsApp desativado");
    });
  const remover = () =>
    rodar(async () => {
      await celular.remover(senha);
      atualizar();
      fechar();
      toast("Celular removido");
    });

  let corpo: React.ReactNode;
  let rodape: React.ReactNode;
  if (estado.isPending) {
    corpo = <Spinner />;
  } else if (estado.error || !e) {
    corpo = <p role="alert">Não foi possível carregar o celular. Tente novamente.</p>;
    rodape = <button className="btn" onClick={fechar}>Fechar</button>;
  } else if (atual === "numero" && e.disponivel) {
    corpo = (
      <form id="celular-form" className="whatsapp-form" onSubmit={(ev) => (ev.preventDefault(), enviarNumero())}>
        <p className="dfa-texto">Cadastre o celular que receberá os códigos por WhatsApp (recuperação de senha e, se desejar, acesso). Apenas números do Brasil, com DDD. Em caso de falha no WhatsApp, o código é enviado por e-mail.</p>
        <Field label="Celular" error={erro && /celular|número|numero/i.test(erro) ? erro : undefined}>
          <Input kind="telefone" type="tel" inputMode="tel" autoComplete="tel-national" required value={numero} onChange={(x) => setNumero(x.target.value)} placeholder="(71) 99999-1234" autoFocus data-testid="celular-numero" />
        </Field>
        <Field label="Sua senha atual" hint="A senha é exigida para alterar o celular. Um aviso é enviado por e-mail.">
          <SenhaInput autoComplete="current-password" required value={senha} onChange={(x) => setSenha(x.target.value)} data-testid="celular-senha" />
        </Field>
        {erro && !/celular|número|numero/i.test(erro) && <Aviso tipo="dan">{erro}</Aviso>}
      </form>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={() => (pendente ? ir("codigo") : ir("inicio"))}>{pendente ? "Voltar" : "Cancelar"}</button>
        <Button className="primary" type="submit" form="celular-form" carregando={busy} disabled={!numero || !senha} data-testid="celular-enviar">Enviar código</Button>
      </>
    );
  } else if (atual === "codigo") {
    corpo = (
      <div className="whatsapp-form">
        <p className="dfa-texto">
          Enviamos um código de 6 dígitos por WhatsApp para <b data-testid="celular-mascarado">{e.numero}</b>. Digite-o abaixo para confirmar o número. O código é válido por 10 minutos. A confirmação do número é feita apenas pelo WhatsApp (o e-mail não comprova que o celular é seu).
        </p>
        <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} erro={erro} desabilitado={busy} onCompleto={confirmar} />
        <ReenvioCodigo restante={restante} ocupado={busy} onReenviar={reenviar} />
        <button type="button" className="dfa-link" onClick={() => ir("numero")} data-testid="celular-outro">Usar outro número</button>
      </div>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={fechar}>Depois</button>
        <Button className="primary" carregando={busy} disabled={codigo.length !== 6} onClick={() => confirmar()} data-testid="celular-confirmar">Confirmar</Button>
      </>
    );
  } else if (atual === "remover") {
    corpo = (
      <form id="celular-remover-form" className="whatsapp-form" onSubmit={(ev) => (ev.preventDefault(), remover())}>
        <p className="dfa-texto">Sem o celular, os códigos passam a ser enviados apenas por e-mail. Confirme com a sua senha atual.</p>
        <Field label="Sua senha atual" error={erro || undefined}>
          <SenhaInput autoComplete="current-password" required value={senha} onChange={(x) => setSenha(x.target.value)} autoFocus data-testid="celular-senha" />
        </Field>
      </form>
    );
    rodape = (
      <>
        <button className="btn ghost" onClick={() => ir("inicio")}>Cancelar</button>
        <Button className="danger" type="submit" form="celular-remover-form" carregando={busy} disabled={!senha} data-testid="celular-remover-ok">Remover celular</Button>
      </>
    );
  } else {
    const canal = e.canal;
    corpo = (
      <>
        <div className="dfa-status">
          <span className="wi on"><DeviceMobile className="ic lg" /></span>
          <div>
            <b data-testid="celular-canal-atual">{canal === "whatsapp" ? "Códigos por WhatsApp" : "Códigos por e-mail"}</b>
            <p>
              Este canal é usado na recuperação de senha{e.codigo_2fa ? " e no acesso" : ""}.
              {canal === "whatsapp" && e.disponivel && !e.whatsapp_agora ? " O WhatsApp está indisponível no momento; os códigos são enviados por e-mail." : " O e-mail é sempre o canal alternativo."}
            </p>
          </div>
        </div>
        <div className="whatsapp-abas" role="group" aria-label="Canal dos códigos">
          <button type="button" aria-pressed={canal === "email"} disabled={busy} onClick={() => canal !== "email" && escolherCanal("email")} data-testid="canal-email">E-mail</button>
          <button type="button" aria-pressed={canal === "whatsapp"} disabled={busy || !e.disponivel || !e.verificado} onClick={() => canal !== "whatsapp" && escolherCanal("whatsapp")} data-testid="canal-whatsapp">WhatsApp</button>
        </div>
        {erro && <Aviso tipo="dan">{erro}</Aviso>}
        {e.disponivel && e.verificado && (
          <div className="dfa-status" data-testid="atendente-cartao">
            <span className="wi"><DeviceMobile className="ic lg" /></span>
            <div style={{ flex: 1 }}>
              <b>Assistente pelo WhatsApp</b>
              <p data-testid="atendente-texto">
                {e.atendente_disponivel
                  ? "Envie mensagens ao número do Nitrous para consultar estoque, preços e pedidos ou solicitar uma ação (executada apenas após a sua resposta SIM). Aplicam-se as suas permissões."
                  : e.atendente
                    ? "Ativado, mas a sua empresa desativou o Assistente pelo WhatsApp. O administrador pode liberar em Assistente › Configurações."
                    : "A sua empresa ainda não liberou o Assistente pelo WhatsApp. O administrador libera em Assistente › Configurações."}
              </p>
            </div>
            <span data-testid="atendente-chave"><Switch checked={e.atendente} label="Conversar com o Assistente pelo WhatsApp" onChange={(v) => (v && !e.atendente_disponivel ? toast("A sua empresa ainda não liberou o Assistente pelo WhatsApp.") : !busy && ligarAtendente(v))} /></span>
          </div>
        )}
        <TelegramCartao />
        <MemoriaCartao />
        <dl className="dfa-dl">
          <dt>E-mail</dt>
          <dd data-testid="celular-email">{e.email}</dd>
          {e.disponivel && (
            <>
              <dt>Celular</dt>
              <dd data-testid="celular-numero-atual">{e.cadastrado ? `${e.numero}${e.verificado ? "" : " (a confirmar)"}` : "Não cadastrado"}</dd>
              {e.verificado && (
                <>
                  <dt>Confirmado em</dt>
                  <dd>{e.verificado_em ? dataHoraBR(e.verificado_em) : "—"}</dd>
                </>
              )}
            </>
          )}
          <dt>Código ao entrar</dt>
          <dd>{e.codigo_2fa ? "Ativado" : "Desativado"}</dd>
        </dl>
        {!e.disponivel && <Aviso>O WhatsApp não está ativado neste ambiente. Os códigos são enviados por e-mail.</Aviso>}
        {e.disponivel && !e.cadastrado && <Aviso>Para receber os códigos por WhatsApp, cadastre e confirme o seu celular. Sem ele, o envio é feito por e-mail.</Aviso>}
        {e.recupera_desde && <Aviso tipo="warn">Por segurança, o número novo é válido para recuperação de senha por WhatsApp apenas a partir de <b>{dataHoraBR(e.recupera_desde)}</b>. Até essa data, o código é enviado por e-mail.</Aviso>}
        {e.codigo_2fa && canal === "whatsapp" && <Aviso>Para alterar ou remover o celular, primeiro desative o código em «Verificação em duas etapas» ou selecione o e-mail.</Aviso>}
        {e.admin_plataforma && (
          <Aviso>
            Você administra a plataforma. <Link to="/plataforma/whatsapp" onClick={fechar} data-testid="celular-plataforma">Conectar o número de WhatsApp da plataforma</Link>
          </Aviso>
        )}
      </>
    );
    const travado = e.codigo_2fa && canal === "whatsapp";
    rodape = (
      <>
        {e.disponivel && e.cadastrado && <button className="btn danger" disabled={travado} onClick={() => ir("remover")} data-testid="celular-remover">Remover celular</button>}
        <span style={{ flex: 1 }} />
        {e.disponivel && <button className="btn" disabled={travado} onClick={() => ir("numero")} data-testid="celular-trocar">{e.cadastrado ? "Alterar número" : "Cadastrar celular"}</button>}
      </>
    );
  }

  return (
    <Modal open={open} onClose={fechar} title="Celular e códigos" footer={rodape}>
      <div style={{ display: "grid", gap: 14 }} data-testid="celular-modal">{corpo}</div>
    </Modal>
  );
}
