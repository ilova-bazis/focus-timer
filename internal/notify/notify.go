package notify

import (
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

type Notifier struct {
	appName string
}

func New(appName string) *Notifier {
	return &Notifier{appName: appName}
}

func (n *Notifier) Send(title, body string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}

	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	call := obj.Call("org.freedesktop.Notifications.Notify", 0,
		n.appName,
		uint32(0),
		"",
		title,
		body,
		[]string{},
		map[string]dbus.Variant{},
		int32((10 * time.Second).Milliseconds()),
	)
	if call.Err != nil {
		return fmt.Errorf("notify: %w", call.Err)
	}

	return nil
}
