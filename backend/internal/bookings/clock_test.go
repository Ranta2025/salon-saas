package bookings_test

import (
	"time"

	"salon-saas/internal/domain"
)

// fixedNow fija el "ahora" de los casos de uso en los tests. Las fixtures piden
// turnos en fechas absolutas (2026-12-01, 2026-03-08...), así que con el reloj
// real se vencen solas al pasar los días. Es el mismo arranque de 2026 que usa
// el arnés HTTP (httpkit).
func fixedNow() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

// mkBooking arma un turno de fixture contra el reloj fijo del paquete. Es el
// reemplazo directo de domain.NewBooking en los tests: mismo contrato, pero sin
// depender de la fecha real. Con NewBooking a secas, las fixtures quedaban en el
// pasado, el error se descartaba con "_" y el test terminaba midiendo el vacío.
func mkBooking(salonID, professionalID, clientName, clientPhone string, startsAt, endsAt time.Time) (domain.Booking, error) {
	return domain.NewBookingAt(salonID, professionalID, clientName, clientPhone, startsAt, endsAt, fixedNow())
}
