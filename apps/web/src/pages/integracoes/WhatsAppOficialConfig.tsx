import { type Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api, useCan } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";

// WhatsApp oficial (Meta Cloud API) na gaveta da Central: o estado da conexão, o endereço do webhook para colar no aplicativo da Meta
// e os modelos de mensagem da conta (a Meta só aceita texto livre dentro de 24 h depois da mensagem do cliente).
// Os segredos (token, app secret, verify token) nunca voltam da API: o formulário genérico da Central só os envia.

const CATEGORIA: Record<string, string> = { utility: "Utilidade", marketing: "Marketing", authentication: "Autenticação", service: "Serviço" };

export function WhatsAppOficialConfig() {
  const can = useCan();
  const ver = can("config.canais.ver") || can("config.canais");
  const estado = useQuery({ queryKey: ["integracoes", "wa-oficial-estado"], queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial")), enabled: ver });
  const e = estado.data;
  const modelos = useQuery({ queryKey: ["integracoes", "wa-oficial-modelos"], queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial/modelos")), enabled: ver && !!e?.conectada });
  if (!ver) return null;
  if (!e) return <ErroOpcoes q={estado} oque="o estado do WhatsApp oficial" />;
  const lista: Schemas["ModeloOficial"][] = modelos.data ?? [];
  return (
    <div className="int-form" data-testid="wa-oficial-config">
      <h5>WhatsApp oficial (Meta)</h5>
      {!e.disponivel && (
        <div className="int-callout warn" role="status">
          <div>
            <b>Desligado neste servidor</b>O WhatsApp oficial só funciona depois que o servidor é configurado (NITROUS_WHATSAPP_OFICIAL). Seus envios continuam pelo provedor atual.
          </div>
        </div>
      )}
      {e.conectada && (
        <>
          <p className="muted" data-testid="wa-oficial-uso">
            {e.em_uso ? "Em uso: o canal de WhatsApp envia por esta conta." : "Conectada, mas o canal de WhatsApp ainda usa outro provedor."}{" "}
            <Link to="/configuracoes/canais-mensagem">Escolher o provedor em Canais de mensagem</Link>
          </p>
          <div className="int-campo">
            <span className="muted">Callback URL do webhook (cole no aplicativo da Meta, em WhatsApp › Configuração)</span>
            <code className="int-codigo" data-testid="wa-oficial-webhook" style={{ overflowWrap: "anywhere" }}>{e.webhook_url || "Defina NITROUS_PUBLIC_API_URL para gerar o endereço."}</code>
            <span className="muted">Verify token: o mesmo texto que você digitou ao conectar. Assine o campo «messages».</span>
          </div>
          <p className="muted">Texto livre só vale por {e.janela_horas} h depois da última mensagem do cliente; fora disso, só modelo aprovado pela Meta.</p>
          <h5>Modelos da conta</h5>
          {modelos.isLoading && <p className="muted">Carregando modelos…</p>}
          <ErroOpcoes q={modelos} oque="os modelos da Meta" />
          {modelos.isSuccess && lista.length === 0 && <p className="muted">Nenhum modelo cadastrado na Meta.</p>}
          {lista.length > 0 && (
            <ul className="int-lista" data-testid="wa-oficial-modelos">
              {lista.map((m) => (
                <li key={`${m.nome}:${m.idioma}`}>
                  <b>{m.nome}</b> <span className="muted">{m.idioma} · {CATEGORIA[m.categoria] ?? m.categoria}</span>
                  <span className={m.aprovado ? "chip ok" : "chip"}> {m.aprovado ? "Aprovado" : m.situacao}</span>
                  <div className="muted" style={{ overflowWrap: "anywhere" }}>{m.corpo}</div>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {!e.conectada && <p className="muted">Conecte a conta acima com os dados do aplicativo da Meta; depois o webhook e os modelos aparecem aqui.</p>}
    </div>
  );
}
