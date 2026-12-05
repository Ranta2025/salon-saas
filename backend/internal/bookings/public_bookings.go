// PublicBookingService: la reserva pública (sin login) de la landing.
// La duración la pone el servicio, el profesional es opcional (se elige uno
// libre) y la garantía anti-solape sigue siendo la EXCLUDE de Postgres: dos
// personas reservando el mismo hueco a la vez terminan en 409 para una.
package bookings

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"salon-saas/internal/domain"
	"salon-saas/internal/kernel"
	"salon-saas/internal/ports"
	"salon-saas/internal/schedules"
)

// PublicBookingInput es el body de POST /public/salons/:slug/bookings ya
// parseado (el handler traduce starts_at a time.Time).
type PublicBookingInput struct {
	ServiceID      string
	ProfessionalID string // vacío = el sistema elige uno libre
	ClientName     string
	ClientPhone    string
	// ClientEmail es opcional: con email, la persona recibe la confirmación y,
	// más tarde, el recordatorio. Vacío = reserva anónima, sin correos.
	ClientEmail string
	StartsAt    time.Time
	ClientOpID  string // reintento del navegador: idempotencia
}

type PublicBookingService struct {
	Salons   ports.SalonRepository
	Services ports.ServiceRepository
	Settings ports.SalonSettingsRepository
	Staff    ports.StaffLister
	Bookings ports.BookingRepository
	// Professionals dice quién hace el servicio: solo esa gente puede recibir
	// el turno (F2c). Si nadie lo hace, la reserva es 409.
	Professionals ports.ProfessionalServiceRepository
	// Hours es el horario semanal del salón y de cada profesional (F2d1): un
	// turno se ofrece solo si entra entero en la ventana efectiva de la persona.
	// nil o sin filas = la ventana única de /settings (comportamiento de hoy).
	Hours ports.WeeklyHoursRepository
	// TimeOff son las ausencias (F2d2): a quien está ausente no se le asigna un
	// turno, y elegirla a mano es 409 (la disponibilidad no la ofrece).
	TimeOff ports.TimeOffRepository
	// Resources es el equipamiento con capacidad (F2e): un turno de un servicio
	// con tipo de equipo ocupa UNA unidad y la reserva guarda cuál. nil o
	// servicio sin tipo = comportamiento de antes.
	Resources ports.ResourceRepository
	// Clients deja la ficha del visitante cuando la reserva entra (E-03). Es
	// opcional como los avisos: nil = este entorno no lleva fichas.
	Clients ports.ClientRepository
	// ClientLinks vincula el turno con ESA ficha después de guardarlo (F5,
	// D3-a). Best-effort: nil o un fallo del UPDATE no tumba la reserva.
	ClientLinks ports.ClientLinkRepository
	// Opcionales: nil = no avisa (tests sin infraestructura).
	Events   ports.EventPublisher
	Notifier Notifier
	// Email a la persona que reserva (T12). Los dos son opcionales: nil = este
	// entorno no manda correos. Mailer sin Emails manda la confirmación pero
	// no deja recordatorio; Emails sin Mailer solo guarda la dirección.
	Mailer ports.MailSender
	Emails ports.BookingEmailRepository
	// Links emite el enlace de un solo uso que viaja en la confirmación (F1).
	// nil = este entorno no emite enlaces y el correo sale con la línea de
	// contacto. Solo se emite para un turno CON email (D1).
	Links ports.BookingLinkRepository
	// AppURL es la base del enlace (APP_URL).
	AppURL string
	// Deposits es la seña online (F11, D8): nil = este entorno no cobra señas y la
	// reserva responde y manda el correo exactamente como hoy.
	Deposits DepositCreator
	// Now decide "ahora" para la regla de no agendar en el pasado y para el
	// CreatedAt del turno. nil = reloj del sistema. Los tests lo fijan para que
	// los fixtures con fecha no se venzan con el calendario.
	Now func() time.Time
}

// now es el reloj del servicio: el inyectado, o el del sistema si no hay.
func (s PublicBookingService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// DepositCreator es lo que la reserva pública necesita de la seña (F11, D8). Lo
// implementa app.DepositService; nil = sin señas.
type DepositCreator interface {
	// CreateForBooking crea (o devuelve) la seña del turno. nil SIN error = el
	// salón no cobra seña (sin política, apagada o precio 0): la reserva sigue
	// como hoy.
	CreateForBooking(order domain.DepositOrder) (*domain.BookingDeposit, error)
}

// PublicPayment es el `payment` ADITIVO del 201 de la reserva pública (D8): el
// depósito, el monto, hasta cuándo se retiene el cupo y la página del banco con
// el id del cargo en el fragmento.
type PublicPayment struct {
	DepositID   string
	AmountCents int
	ExpiresAt   time.Time
	PayURL      string
	Simulated   bool
}

// depositOutcome transporta la seña creada hacia el handler sin cambiar la firma
// de Book (los llamadores de hoy siguen recibiendo (Booking, error)).
type depositOutcome struct{ payment *PublicPayment }

// Book agenda un turno público. Errores: 404 (slug/profesional inexistente),
// 400 (datos faltantes, servicio inactivo, fuera de horario, en el pasado) y
// 409 (hueco tomado, sin profesional libre).
func (s PublicBookingService) Book(slug string, in PublicBookingInput) (domain.Booking, error) {
	return s.book(slug, in, nil)
}

// BookWithDeposit es la reserva pública CON seña (F11, D8): el mismo camino que
// Book más la seña cuando la política está activa y el monto es > 0. En ese caso
// la confirmación por correo NO sale acá: sale cuando el banco confirma el pago
// (D7). Si el cargo no se puede crear, la reserva se cancela por el camino
// existente y el cliente recibe el error de servidor de hoy.
func (s PublicBookingService) BookWithDeposit(slug string, in PublicBookingInput) (domain.Booking, *PublicPayment, error) {
	out := &depositOutcome{}
	b, err := s.book(slug, in, out)
	if err != nil {
		return b, nil, err
	}
	return b, out.payment, nil
}

func (s PublicBookingService) book(slug string, in PublicBookingInput, out *depositOutcome) (domain.Booking, error) {
	salon, err := s.Salons.FindBySlug(strings.TrimSpace(slug))
	if err != nil {
		return domain.Booking{}, err
	}
	if in.StartsAt.IsZero() {
		return domain.Booking{}, fmt.Errorf("%w: falta el horario del turno", domain.ErrValidation)
	}
	opID := strings.TrimSpace(in.ClientOpID)
	// Idempotencia antes de mirar la agenda: el reintento devuelve la reserva
	// original aunque su hueco ya esté ocupado (por ella misma).
	if opID != "" {
		existing, err := s.Bookings.FindByClientOpID(salon.ID, opID)
		if err == nil {
			// F11/D8: el mismo client_op_id devuelve el MISMO payment (un solo
			// cargo). Es una LECTURA: si no hay seña no se crea nada acá.
			if out != nil {
				out.payment = s.replayPayment(salon.ID, existing)
			}
			return existing, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.Booking{}, err
		}
	}

	// El email es opcional, pero si viene tiene que ser un email (misma regla
	// que la ficha del mostrador). Se valida ANTES de agendar: un turno creado
	// con un email que la persona no puede recibir no le sirve a nadie.
	clientEmail, err := domain.NormalizeAndValidateEmail(in.ClientEmail)
	if err != nil {
		return domain.Booking{}, err
	}

	settings, err := kernel.LoadSalonSettings(s.Settings, salon.ID)
	if err != nil {
		return domain.Booking{}, err
	}
	loc, err := settings.Location()
	if err != nil {
		return domain.Booking{}, err
	}
	service, err := resolvePublicService(s.Services, salon.ID, in.ServiceID)
	if err != nil {
		return domain.Booking{}, err
	}
	staff, err := s.Staff.ListStaff(salon.ID)
	if err != nil {
		return domain.Booking{}, err
	}
	// Quién puede recibir ESTE turno: quien atiende y hace el servicio. El
	// oficio no alcanza, la marca attends tampoco: el servicio manda (F2c).
	eligible, err := s.professionalIDs(salon.ID, service.ID)
	if err != nil {
		return domain.Booking{}, err
	}

	// Horario semanal (F2d1): sin filas todo esto es la ventana única de antes.
	single, err := schedules.SingleWindow(settings)
	if err != nil {
		return domain.Booking{}, err
	}
	weekly, err := schedules.SalonWeeklyHours(s.Hours, salon.ID)
	if err != nil {
		return domain.Booking{}, err
	}
	segments, err := schedules.MemberHours(s.Hours, salon.ID)
	if err != nil {
		return domain.Booking{}, err
	}

	startsAt := in.StartsAt.UTC()
	endsAt := startsAt.Add(time.Duration(service.DurationMin) * time.Minute)
	// El día y el minuto son los del salón, no los de UTC: un domingo 23:30 en
	// CDMX es lunes en UTC y sigue siendo domingo para la agenda.
	weekday := domain.IsoWeekday(startsAt, loc)
	startMin := localMinutes(startsAt, loc)
	endMin := startMin + service.DurationMin

	// La ventana del salón de ESE día. Si el salón abre, el turno tiene que
	// entrar completo (400, como siempre). Si el día está cerrado no hay ventana
	// y tampoco hay nadie con horario: la reserva cae en el 409 de abajo, que es
	// la misma respuesta que la disponibilidad ({"slots":[]}).
	salonWindows, err := schedules.SalonWindow(weekly, single, weekday)
	if err != nil {
		return domain.Booking{}, err
	}
	if len(salonWindows) > 0 && !salonWindows[0].Contains(startMin, endMin) {
		return domain.Booking{}, fmt.Errorf("%w: el horario elegido está fuera del horario del salón", domain.ErrValidation)
	}

	// Quién TRABAJA en ese horario: el turno tiene que caber entero en su ventana
	// efectiva (salón ∩ sus tramos). Sin nadie con ventana ese día no hay hueco.
	scheduled := make(map[string]bool, len(staff))
	for _, m := range staff {
		fits, err := domain.DayPlan{Single: single, Weekly: weekly, Segments: segments[m.ID]}.Fits(weekday, startMin, endMin)
		if err != nil {
			return domain.Booking{}, err
		}
		if fits {
			scheduled[m.ID] = true
		}
	}

	// Ausencias (F2d2): a quien está ausente no se le asigna el turno, y elegirla
	// a mano es el mismo 409 que "no trabaja en ese horario" (la disponibilidad
	// no la ofrece, así que la reserva no puede entrar por atrás).
	absences, err := schedules.TimeOffRange(s.TimeOff, salon.ID, startsAt, endsAt)
	if err != nil {
		return domain.Booking{}, err
	}
	away := schedules.AwaySet(absences, startsAt, endsAt)

	// Equipo (F2e, S-F2e-4): si el servicio exige un tipo, el turno ocupa UNA
	// unidad y sin ninguna activa no hay hueco (409, nunca 500).
	units, err := s.equipment(salon.ID, service.ResourceTypeID)
	if err != nil {
		return domain.Booking{}, err
	}

	professionalID := strings.TrimSpace(in.ProfessionalID)
	if professionalID != "" {
		if !staffHas(staff, professionalID) {
			return domain.Booking{}, domain.ErrNotFound
		}
		if !eligible[professionalID] {
			return domain.Booking{}, fmt.Errorf("%w: el profesional elegido no hace ese servicio", domain.ErrValidation)
		}
		if !scheduled[professionalID] || away[professionalID] {
			// No trabaja en ese horario (o está ausente): la disponibilidad no
			// ofrece ese hueco.
			return domain.Booking{}, fmt.Errorf("%w: el horario ya no está disponible", domain.ErrAlreadyExists)
		}
	}

	// Candidatos en orden: el elegido a mano o quien atiende, hace el servicio,
	// trabaja ese horario y está presente (F2a/F2c/F2d1/F2d2).
	candidates := []string{professionalID}
	msg := "el horario ya no está disponible"
	if professionalID == "" {
		candidates = s.freeProfessionals(staff, eligible, scheduled, away)
		msg = "no hay profesional libre en ese horario"
	}

	// Un turno ocupa UNA profesional Y UNA unidad. La EXCLUDE de Postgres decide
	// el doble turno; si rechaza el par (otra reserva entró entre el chequeo y el
	// INSERT), se reintenta con OTRO par hasta MaxBookingAttempts veces. Nunca
	// 500 y nunca dos turnos en la misma unidad/hora.
	// Se prueba CADA par posible antes de rendirse: con las escrituras
	// serializadas por salón, un intento fallido significa que ese par ya está
	// tomado, no un interbloqueo, así que si queda un par libre se lo encuentra
	// (un "sin lugar" falso es peor que un 500: la clienta se va).
	attempts := MaxBookingAttempts
	if pairs := len(candidates) * maxInt(1, len(units)); pairs > attempts {
		attempts = pairs
	}
	if attempts > MaxPairAttempts {
		attempts = MaxPairAttempts
	}
	busy := make(map[string]bool, attempts)
	var booking domain.Booking
	for attempt := 0; attempt < attempts; attempt++ {
		prof, unit, err := s.pickPair(salon.ID, candidates, units, startsAt, endsAt, busy, msg)
		if err != nil {
			return domain.Booking{}, err
		}
		candidate, err := domain.NewBookingAt(salon.ID, prof, in.ClientName, in.ClientPhone, startsAt, endsAt, s.now())
		if err != nil {
			return domain.Booking{}, err
		}
		candidate.ClientOpID = opID
		// El turno guarda qué se va a hacer: es lo que después permite contar
		// servicios, comisiones y "N profesionales lo hacen".
		candidate.ServiceID = service.ID
		candidate.ResourceUnitID = unit
		err = s.Bookings.Save(candidate)
		if err == nil {
			booking = candidate
			break
		}
		if !errors.Is(err, domain.ErrAlreadyExists) {
			return domain.Booking{}, err
		}
		// Carrera real: la EXCLUDE dejó pasar a otro. El reintento con op id
		// devuelve la reserva que sí entró.
		if opID != "" {
			if existing, rerr := s.Bookings.FindByClientOpID(salon.ID, opID); rerr == nil {
				if out != nil {
					out.payment = s.replayPayment(salon.ID, existing)
				}
				return existing, nil
			}
		}
		busy[pairKey(prof, unit)] = true
	}
	if booking.ID == "" {
		return domain.Booking{}, fmt.Errorf("%w: %s", domain.ErrAlreadyExists, msg)
	}
	b := booking

	// La ficha del visitante se escribe DESPUÉS de la reserva y no puede
	// tumbarla: el turno es lo que la persona pidió (E-03). Si falla, queda el
	// detalle en el log y la ficha se puede crear a mano desde el mostrador.
	// El turno se vincula con ESA ficha (nueva o reusada) por id (F5, D3-a): el
	// vínculo es un UPDATE aparte y también best-effort.
	if clientID := s.upsertClient(salon.ID, b.ClientName, b.ClientPhone); clientID != "" && s.ClientLinks != nil {
		if err := s.ClientLinks.LinkBookingByID(salon.ID, b.ID, clientID); err != nil {
			log.Printf("reserva pública: vincular la ficha del turno %s en el salón %s: %v", b.ID, salon.ID, err)
		}
	}

	// La dirección para la confirmación y el recordatorio. Best-effort igual
	// que la ficha: si la DB falla, el turno ya entró y la confirmación se
	// manda igual (lo único que se pierde es el recordatorio).
	if clientEmail != "" && s.Emails != nil {
		if err := s.Emails.Save(salon.ID, b.ID, clientEmail); err != nil {
			// Sin la dirección en el log (dato personal): turno y salón alcanzan.
			log.Printf("reserva pública: guardar el email del turno %s en el salón %s: %v", b.ID, salon.ID, err)
		}
	}

	kernel.Publish(s.Events, ports.Event{
		Type:    "booking.created",
		SalonID: salon.ID,
		Data: map[string]any{
			"id":              b.ID,
			"professional_id": b.ProfessionalID,
			"client_name":     b.ClientName,
			"starts_at":       b.StartsAt.Format(time.RFC3339),
			"ends_at":         b.EndsAt.Format(time.RFC3339),
			"status":          string(b.Status),
		},
		TS: b.CreatedAt,
	})
	kernel.Notify(s.Notifier, salon.ID, "", "Nuevo turno",
		b.ClientName+" · "+FormatSalonTime(settings, b.StartsAt)+" (reserva web)", domain.KindBooking)
	// El enlace de un solo uso para cambiar o cancelar (F1/D1): un token NUEVO por
	// cada email enviado y solo para un turno con email. Si no se puede emitir, la
	// confirmación sale igual con la línea de contacto: el turno ya está agendado
	// y un enlace que falta no puede dejar a la persona sin su correo.
	link := ""
	if clientEmail != "" && s.Links != nil {
		if _, token, err := kernel.MintBookingLink(s.Links, salon.ID, b.ID, time.Now().UTC()); err != nil {
			// Sin el token en el log: el id del turno y el salón alcanzan.
			log.Printf("reserva pública: emitir el enlace del turno %s en el salón %s: %v", b.ID, salon.ID, err)
		} else {
			link = kernel.BookingLinkURL(s.AppURL, token)
		}
	}
	// La confirmación sale en segundo plano: la respuesta 201 no espera al SMTP.
	// F11 (D8): con seña activa el correo NO sale acá —sale cuando el banco la
	// confirma (D7)— y sin seña sale exactamente como hoy.
	if out == nil {
		s.sendBookingConfirmation(salon.Name, b, clientEmail, settings, link)
		return b, nil
	}
	payment, err := s.createDeposit(salon.ID, b, service)
	if err != nil {
		// El cargo no se pudo crear: la reserva se cancela por el camino
		// existente y el cliente recibe el error de servidor que ya conoce.
		s.cancelDepositBooking(b)
		return domain.Booking{}, err
	}
	out.payment = payment
	if payment == nil {
		// Política apagada, ausente o precio 0: respuesta y correo de hoy.
		s.sendBookingConfirmation(salon.Name, b, clientEmail, settings, link)
	}
	return b, nil
}

// createDeposit pide la seña del turno (D4/D8). nil = no hay seña que cobrar.
func (s PublicBookingService) createDeposit(salonID string, b domain.Booking, service domain.Service) (*PublicPayment, error) {
	if s.Deposits == nil {
		return nil, nil
	}
	deposit, err := s.Deposits.CreateForBooking(domain.DepositOrder{
		SalonID:     salonID,
		BookingID:   b.ID,
		PriceCents:  service.PriceCents,
		ClientOpID:  b.ClientOpID,
		Description: service.Name,
	})
	if err != nil {
		return nil, err
	}
	if deposit == nil {
		return nil, nil
	}
	return &PublicPayment{
		DepositID:   deposit.ID,
		AmountCents: deposit.AmountCents,
		ExpiresAt:   deposit.ExpiresAt,
		PayURL:      strings.TrimRight(s.AppURL, "/") + "/pagar#" + deposit.ChargeID,
		Simulated:   true,
	}, nil
}

// depositHealWindow acota cuándo un reintento puede CREAR la seña de un turno
// agendado que no la tiene: solo el rastro de un fallo reciente (el cargo falló y la
// compensación no llegó a cancelar el turno). Un turno viejo, de antes de activar la
// política, nunca recibe una seña retroactiva.
const depositHealWindow = 30 * time.Minute

// replayPayment devuelve la seña de un turno en un reintento (D8: el MISMO payment).
// Si el turno sigue agendado, es reciente y no tiene seña, la CREA con el precio real
// (idempotente por turno): nunca se devuelve gratis una reserva cuyo cargo falló y
// cuya compensación también (F11 native review R4-COMPENSATION). En cualquier otro
// caso es solo lectura (PriceCents 0 no crea ningún cargo).
func (s PublicBookingService) replayPayment(salonID string, b domain.Booking) *PublicPayment {
	if s.Deposits == nil || b.Status == domain.BookingCancelled {
		return nil // a dead booking never offers a payment link (F11 verifier V2)
	}
	order := domain.DepositOrder{SalonID: salonID, BookingID: b.ID}
	if b.Status == domain.BookingBooked && b.ServiceID != "" && s.now().Sub(b.CreatedAt) <= depositHealWindow {
		if svc, err := s.Services.FindByID(salonID, b.ServiceID); err == nil {
			order.PriceCents, order.ClientOpID, order.Description = svc.PriceCents, b.ClientOpID, svc.Name
		}
	}
	deposit, err := s.Deposits.CreateForBooking(order)
	if err != nil || deposit == nil {
		return nil
	}
	return &PublicPayment{
		DepositID:   deposit.ID,
		AmountCents: deposit.AmountCents,
		ExpiresAt:   deposit.ExpiresAt,
		PayURL:      strings.TrimRight(s.AppURL, "/") + "/pagar#" + deposit.ChargeID,
		Simulated:   true,
	}
}

// cancelDepositBooking deshace el turno cuando el cargo no se pudo crear. Con el
// adaptador real lo cancela Y suelta su client_op_id en UN solo paso (si fallara,
// el turno sigue agendado sin seña y el reintento crea la seña: replayPayment); sin
// esa capacidad usa la MISMA regla del panel (SetStatus(cancelled)) y el MISMO
// repositorio. Best-effort: el error del cargo manda (F11 native review
// R4-RETRY-CANCELLED y R4-COMPENSATION).
func (s PublicBookingService) cancelDepositBooking(b domain.Booking) {
	if atomic, ok := s.Bookings.(cancelReleaser); ok {
		if err := atomic.CancelBookingReleasingClientOp(b.SalonID, b.ID); err != nil {
			log.Printf("reserva pública: cancelar el turno %s del salón %s sin seña: %v", b.ID, b.SalonID, err)
		}
		return
	}
	cancelled, err := b.SetStatus(domain.BookingCancelled)
	if err != nil {
		return
	}
	if err := s.Bookings.Update(cancelled); err != nil {
		log.Printf("reserva pública: cancelar el turno %s del salón %s sin seña: %v", b.ID, b.SalonID, err)
	}
}

// cancelReleaser is the OPTIONAL capability of a booking repository to cancel a
// booking and free its idempotency key atomically (not part of the shared port, so
// no other implementation or fake has to change).
type cancelReleaser interface {
	CancelBookingReleasingClientOp(salonID, bookingID string) error
}

// upsertClient deja la ficha del visitante en el salón de la reserva. Busca
// primero para NO duplicar: por teléfono normalizado (la misma persona suele
// escribirlo distinto) y, si no dejó teléfono, por nombre exacto.
//
// Si la ficha ya existe no se toca: la del mostrador puede tener notas, fotos y
// un nombre corregido a mano que una reserva desde la web no tiene por qué
// pisar. Best-effort a propósito: la reserva ya entró.
// Devuelve el id de la ficha (la reusada o la nueva) o "" si no se pudo: es lo
// que el vínculo del turno (D3-a) necesita, y no cambia ninguna de las búsquedas
// que ya existían.
func (s PublicBookingService) upsertClient(salonID, name, phone string) string {
	if s.Clients == nil {
		return ""
	}
	phoneNorm := domain.NormalizePhone(phone)
	var found domain.Client
	var err error
	if phoneNorm != "" {
		found, err = s.Clients.FindByPhone(salonID, phoneNorm)
	} else {
		found, err = s.Clients.FindByName(salonID, strings.TrimSpace(name))
	}
	switch {
	case err == nil:
		return found.ID // ya tiene ficha
	case !errors.Is(err, domain.ErrNotFound):
		log.Printf("reserva pública: buscar ficha en el salón %s: %v", salonID, err)
		return ""
	}
	c, err := domain.NewClient(salonID, name, phone, "", "")
	if err != nil {
		log.Printf("reserva pública: ficha inválida en el salón %s: %v", salonID, err)
		return ""
	}
	if err := s.Clients.Save(c); err != nil {
		log.Printf("reserva pública: guardar ficha en el salón %s: %v", salonID, err)
		return ""
	}
	return c.ID
}

// MaxBookingAttempts es cuántas veces se reintenta un par (profesional, unidad)
// cuando la EXCLUDE rechaza el guardado por la carrera (S-F2e-4).
const MaxBookingAttempts = 3

// MaxPairAttempts acota el barrido de pares (profesional, unidad) de una
// reserva: 5 profesionales x 6 unidades ya son 30 intentos.
const MaxPairAttempts = 40

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// equipment resuelve las unidades ACTIVAS del tipo de equipo del servicio. Sin
// tipo devuelve nil (el turno no ocupa unidad). Sin unidades activas es 409:
// el servicio está configurado pero hoy no se puede atender.
func (s PublicBookingService) equipment(salonID, typeID string) ([]domain.ResourceUnit, error) {
	if strings.TrimSpace(typeID) == "" {
		return nil, nil
	}
	if s.Resources == nil {
		return nil, fmt.Errorf("%w: el horario ya no está disponible", domain.ErrAlreadyExists)
	}
	units, err := s.Resources.ActiveUnits(salonID, typeID)
	if err != nil {
		return nil, err
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("%w: el horario ya no está disponible", domain.ErrAlreadyExists)
	}
	return units, nil
}

// freeProfessionals son los candidatos que HACEN el servicio, TRABAJAN ese
// horario (F2d1) y están presentes (F2d2), en el orden del equipo. Que estén
// libres de turno se mira al elegir el par: el estado cambia entre reintentos.
func (s PublicBookingService) freeProfessionals(staff []domain.StaffMember, eligible, scheduled, away map[string]bool) []string {
	out := make([]string, 0, len(staff))
	for _, m := range staff {
		// Solo quien atiende: un dueño/administración sin la marca no recibe
		// turnos por asignación automática (F2a).
		if !m.Bookable() {
			continue
		}
		// Y solo quien hace el servicio (F2c).
		if !eligible[m.ID] {
			continue
		}
		// Y solo quien tiene ventana en ese horario (F2d1): el descanso y el día
		// libre no se saltean con la asignación automática.
		if !scheduled[m.ID] {
			continue
		}
		// Y solo quien está: las vacaciones y los días libres puntuales tampoco
		// se saltean (F2d2).
		if away[m.ID] {
			continue
		}
		out = append(out, m.ID)
	}
	return out
}

// pickPair elige la combinación (profesional, unidad) a intentar: un
// profesional sin turno en el hueco y una unidad ACTIVA libre en todo el
// intervalo, salteando los pares que ya rechazó la DB. Sin combinación posible
// es 409 con el mensaje del camino (asignación automática o profesional
// elegido), nunca un 500.
func (s PublicBookingService) pickPair(salonID string, candidates []string, units []domain.ResourceUnit, start, end time.Time, attempted map[string]bool, msg string) (string, string, error) {
	var busy []domain.UnitOccupancy
	if units != nil {
		var err error
		busy, err = s.Resources.OccupiedUnits(salonID, start.UTC(), end.UTC(), "")
		if err != nil {
			return "", "", err
		}
	}
	noRoom := fmt.Errorf("%w: %s", domain.ErrAlreadyExists, msg)
	for _, prof := range candidates {
		taken, err := s.Bookings.FindOverlapping(salonID, prof, start, end)
		if err != nil {
			return "", "", err
		}
		if len(taken) > 0 {
			continue
		}
		if units == nil {
			if !attempted[pairKey(prof, "")] {
				return prof, "", nil
			}
			continue
		}
		free := domain.FreeUnits(units, busy, start, end)
		for _, u := range free {
			if !attempted[pairKey(prof, u.ID)] {
				return prof, u.ID, nil
			}
		}
	}
	return "", "", noRoom
}

// pairKey identifica un par intentado para no repetirlo en los reintentos.
func pairKey(professionalID, unitID string) string { return professionalID + "|" + unitID }

// professionalIDs devuelve el conjunto de miembros que hacen el servicio, para
// preguntarlo una sola vez por reserva.
func (s PublicBookingService) professionalIDs(salonID, serviceID string) (map[string]bool, error) {
	list, err := s.Professionals.ListProfessionalsFor(salonID, serviceID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, m := range list {
		out[m.ID] = true
	}
	return out, nil
}

// staffHas dice si userID atiende en el salón.
func staffHas(staff []domain.StaffMember, userID string) bool {
	for _, m := range staff {
		if m.ID == userID && m.Bookable() {
			return true
		}
	}
	return false
}

// resolvePublicService resuelve un servicio ACTIVO del salón. Para el público,
// un servicio inactivo o de otro tenant no existe en la carta (400).
func resolvePublicService(services ports.ServiceRepository, salonID, serviceID string) (domain.Service, error) {
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return domain.Service{}, fmt.Errorf("%w: falta el servicio", domain.ErrValidation)
	}
	service, err := services.FindByID(salonID, serviceID)
	if err != nil {
		return domain.Service{}, fmt.Errorf("%w: el servicio no está disponible en este salón", domain.ErrValidation)
	}
	if !service.Active {
		return domain.Service{}, fmt.Errorf("%w: el servicio no está disponible en este salón", domain.ErrValidation)
	}
	return service, nil
}
