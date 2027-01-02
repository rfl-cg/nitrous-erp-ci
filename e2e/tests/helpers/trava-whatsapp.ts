import { travar, type Trava } from "./trava";

// O número de WhatsApp da plataforma no provedor simulado é UM por API (estado global): quem o derruba (escrita) não roda junto com quem
// precisa dele de pé (leitura).
export type { Trava };
export const travarWhatsApp = (escrita: boolean, id: string, limiteMs?: number) => travar("wa", escrita, id, limiteMs);
