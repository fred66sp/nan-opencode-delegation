# Asignación de modelos y gestión de la suscripción OpenCode Go

Estado: vigente · Última revisión: 2026-12-27 ·
Próxima revisión: 2027-01-27 · Responsable: Alfredo

## 1. Contexto

La suscripción vigente es **OpenCode Go** ($10/mes). No hay suscripción nan-builders. Como
respaldo cuando se agoten los límites hay tres vías adicionales: la API de DeepSeek, la API de
SubQ y la suscripción **ChatGPT Plus** (proveedor `openai`).

Hechos comprobados el 2026-12-27:

- `opencode models` expone 34 modelos de `opencode-go`, además de los proveedores
  `console-deepseek`, `deepseek`, `subq`, `openai`, `opencode` (modelos gratuitos) y `nan`
  (sin suscripción: no se usa).
- `opencode-go/subq-savant-1.4-free` ya no está en el catálogo y `models.dev` lo marca
  `deprecated`.
- Uso de los últimos 30 días (MCP de OpenCode Console): 2 826 peticiones, 7,64 USD. Los
  modelos con más coste son `deepseek-v4.1-flash` (1 209 peticiones, 2,84 USD),
  `glm-5.3-fast` (36, 2,20 USD) y `gemini-4-argon` (10, 2,00 USD).
- Asignación revisada el 2026-12-27: todos los agentes usan modelos `opencode-go/*`; el
  orchestrator usa `opencode-go/subq-savant-1.5#high`, que sustituye al retirado
  `opencode-go/subq-savant-1.4-free#high`.

## 2. Cómo funcionan los límites de Go

- El allowance de los modelos de pago es compartido: usar un modelo caro consume el mismo
  presupuesto que uno barato.
- Ventanas: 5 horas = 20 % del mensual (la ventana empieza con el primer uso), semanal = 50 %
  (reinicia el lunes a las 00:00 UTC) y mensual = el ciclo de facturación.
- Cada modelo tiene su propio presupuesto mensual dentro del allowance; los hay de $15 a $200.
  Un modelo de $15 no puede cubrir todo el mes: conviene mantener un modelo de $60-$100 como
  caballo de batalla.
- «Use balance» está apagado en Go y Plus (en Teams viene encendido). Si se enciende, al agotar
  el límite se cobra del saldo de la consola sin más aviso: se mantiene apagado.
- Al llegar al límite, los modelos gratuitos de Go siguen funcionando.
- La familia DeepSeek cobra el doble en tarifa Peak: 01-04 y 06-10 UTC de lunes a viernes
  (02-05 y 07-11 en España); fines de semana enteros son Off-Peak.
- Los plazos de 3, 6 y 12 meses rebajan el precio un 5 %, 7,5 % y 10 %: si Go se mantiene un
  año, el plazo de 12 meses son $108 en vez de $120.

## 3. Asignación acordada

El principio: el modelo caro para pensar y revisar; los baratos para construir, documentar y
buscar. La calidad por rol no está medida en este entorno, así que la tabla se ajusta con uso
real en cada revisión.

| Agente | Modelo (`proveedor/modelo#variante`) | Por qué |
|---|---|---|
| orchestrator | `opencode-go/subq-savant-1.5#high` | Sustituto de `subq-savant-1.4-free`, retirado del catálogo; misma familia y contexto de 4M, $0,10 entrada / $0,50 salida por millón de tokens. Su retención no está verificada: no figura en la lista de 0 retención, así que no se usa con datos sensibles hasta confirmarla. Alternativa durable sin retención: `opencode-go/kimi-k3.1-pro-fast#high`. |
| review | `opencode-go/glm-5.3-fast#max` | Familia distinta del implementador, para no heredar su sesgo. El `#max` se reserva aquí: las revisiones son cortas. |
| verify | `opencode-go/glm-5.3-flash#high` | Contraste independiente del implementador; en las pruebas publicadas fue el modelo de auditoría. |
| general | `opencode-go/deepseek-v4.1-flash#high` | Caballo de batalla: $100 de presupuesto y ~216k requests/mes en Go, con caché barata. |
| docs | `opencode-go/deepseek-v4.1-flash#high` | Prosa y CHANGELOG: no necesita un modelo caro. |
| explore | `opencode-go/hy4-flash#none` | La request más barata del catálogo (~$0.00033) con $100 de presupuesto; sin razonamiento, para leer mucho. |
| ui | `opencode-go/deepseek-v4.1-flash#high` | Playwright exige seguir instrucciones, no razonar: modelo barato y suficiente. |

Modelo por defecto fuera de agentes: `"model": "opencode-go/deepseek-v4.1-flash"` (la raíz no
admite `#variante`) y `"default_agent": "orchestrator"`, para que una sesión nueva no caiga en un
proveedor fuera de Go ni en un modelo que entrene con los datos. Se aplican en la raíz de
`~/.config/opencode/opencode.jsonc` y en la plantilla `config/opencode.jsonc`.

Dónde se aplica: `agents/*.md` del paquete (orchestrator, review, verify, docs, ui) y
`~/.config/opencode/opencode.jsonc` (general, explore, modelo y agente por defecto); la
plantilla `config/opencode.jsonc` repite estas claves para instalaciones limpias.

## 4. Privacidad y retención

- **0 retención:** GLM, Kimi, Qwen, MiMo, MiniMax, Hy4, Step 5 y DeepSeek (su acuerdo ZDR se
  renueva cada mes y vence el 2026-12-31).
- **Retención de 30 días o más:** GPT 6 Luna, Claude Haiku 5.5, Grok 4.7 y Muse Ember (30
  días), Gemini 4 Argon (55 días).
- **Modelos gratuitos:** Beam Contributor entrena con los prompts e Iceman los usa para
  mejorar el modelo. Nunca con código o datos de clientes.
- **SubQ Savant 1.5:** no aparece en la lista de 0 retención; su política de retención no se ha
  verificado en esta revisión. No usarlo con datos de clientes hasta confirmarla.

Para trabajo con datos de clientes se usan solo modelos de 0 retención.

## 5. Respaldos cuando se agotan los límites

Por orden: primero lo ya pagado, al final el pago por uso.

1. **Modelos gratuitos de Go:** siguen disponibles al llegar al límite; valen para trabajo
   desechable o no sensible.
2. **ChatGPT Plus (`openai/*`):** suscripción ya pagada; cubre los modelos `openai` habilitados
   en esta instalación, con sus propios límites y la retención de OpenAI.
3. **API de SubQ (`subq/*`):** cuota y facturación propias del proveedor; revisar sus términos
   de retención antes de usarla con datos sensibles.
4. **API de DeepSeek (`deepseek/*`):** pago por token contra el saldo; tarifa Off-Peak fuera de
   la franja Peak y ZDR hasta el 2026-12-31.
5. **«Use balance»:** descartado por defecto; solo con decisión explícita y por escrito.

## 6. Revisión mensual

Cada revisión recorre esta lista y actualiza la fecha y la tabla de este documento:

1. Leer el consumo en la consola Go o con `GET https://opencode.ai/inference/go/v1/usage`
   (medidores `rolling`, `weekly` y `monthly` con `status`, `percent` y `resetsAt`).
2. Si la ventana de 5 horas o la semanal frenan el trabajo a menudo, valorar Go Plus ($40);
   con el volumen actual no está justificado.
3. Revisar el catálogo Go: modelos nuevos, retirados o renombrados, y cambios de precio o de
   presupuesto por modelo.
4. Revisar retención y privacidad: sobre todo el ZDR de DeepSeek (se renueva cada mes) y la
   retención de SubQ Savant 1.5.
5. Comprobar que «Use balance» sigue apagado.
6. Revisar si los respaldos (ChatGPT Plus, SubQ, DeepSeek) siguen activos y con qué saldo.
7. Anotar la tabla por agente/modelo desde `deck_list` con `state: all` (encargos, aceptados, parciales y bloqueados) y usarla solo como indicio: con el volumen actual la muestra no demuestra causalidad.

## 7. Criterios de cambio

- SubQ Savant 1.5 deja de estar disponible o sube de precio: orchestrator pasa a
  `opencode-go/kimi-k3.1-pro-fast#high`.
- Decisión del 2026-12-27: ante la retirada de `opencode-go/subq-savant-1.4-free`, orchestrator
  usa `opencode-go/subq-savant-1.5#high`.
- Trabajo con datos de clientes: orchestrator pasa a la alternativa durable y no se usan los
  modelos gratuitos que retienen datos.
- La ventana de 5 horas frena al menos tres veces al mes: valorar Go Plus.
- Un modelo asignado se retira o cambia de nombre: actualizar el ID en la tabla y en la
  configuración el mismo día.
- El volumen baja: volver a modelos de presupuesto $60.

## 8. Fuentes

- Documentación oficial de Go: <https://opencode.ai/docs/console/go> y consola
  <https://opencode.ai/console/go> (precios, límites, privacidad).
- Página secundaria con capacidad por modelo y pruebas de campo:
  <https://odooexperto.com/opencode-go>.
- Catálogo local: `opencode models` y la herramienta de modelos de OpenCode de esta instalación.
