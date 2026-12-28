package transport

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newTestClient dials the test socket and returns a newline-framed Conn for it.
func newTestClient(t *testing.T, path string) Conn {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return NewStdio(c, c)
}

// readJSON reads one message from a conn, failing the test on error.
func readJSON(t *testing.T, c Conn) json.RawMessage {
	t.Helper()
	m, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return m
}

// readWithTimeout reads one message or reports false if none arrives within d.
func readWithTimeout(t *testing.T, c Conn, d time.Duration) (json.RawMessage, bool) {
	t.Helper()
	type out struct {
		m   json.RawMessage
		err error
	}
	ch := make(chan out, 1)
	go func() {
		m, err := c.ReadMessage()
		ch <- out{m, err}
	}()
	select {
	case o := <-ch:
		if o.err != nil {
			t.Fatalf("read: %v", o.err)
		}
		return o.m, true
	case <-time.After(d):
		return nil, false
	}
}

// msgField returns a raw field of a JSON message.
func msgField(t *testing.T, m json.RawMessage, field string) json.RawMessage {
	t.Helper()
	mm, err := parseObject(m)
	if err != nil {
		t.Fatalf("parse %s: %v", field, err)
	}
	return mm[field]
}

// TestHubResponseRouting verifies that responses are routed back to the owning
// conn with the client's original id restored — even when two clients use the
// same id (the collision the hub must disambiguate via internal remapping).
func TestHubResponseRouting(t *testing.T) {
	sock, path := newTestSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	attach := func() Conn {
		client := newTestClient(t, path)
		sc, err := sock.Accept()
		if err != nil {
			t.Fatalf("accept: %v", err)
		}
		hub.AddConn(sc)
		return client
	}
	clientA := attach()
	clientB := attach()

	// A sends id=1; the hub assigns it a unique internal id.
	if err := clientA.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"doit","params":{"who":"A"}}`)); err != nil {
		t.Fatalf("A write: %v", err)
	}
	mA, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read A: %v", err)
	}
	hubIDa, _ := extractRequestID(mA)

	// B sends the SAME id (1); the hub must assign a different internal id.
	if err := clientB.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"doit","params":{"who":"B"}}`)); err != nil {
		t.Fatalf("B write: %v", err)
	}
	mB, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read B: %v", err)
	}
	hubIDb, _ := extractRequestID(mB)
	if string(hubIDa) == string(hubIDb) {
		t.Fatalf("hub failed to remap colliding client ids: both %s", hubIDa)
	}

	// Respond to each internal id. Each must land on its owner with id=1 back.
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(hubIDa) + `,"result":"toA"}`)); err != nil {
		t.Fatalf("respond A: %v", err)
	}
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(hubIDb) + `,"result":"toB"}`)); err != nil {
		t.Fatalf("respond B: %v", err)
	}

	gotA := readJSON(t, clientA)
	if id := msgField(t, gotA, "id"); string(id) != "1" {
		t.Fatalf("A response id = %s, want 1 (original restored)", id)
	}
	if r := msgField(t, gotA, "result"); string(r) != `"toA"` {
		t.Fatalf("A result = %s, want toA", r)
	}
	gotB := readJSON(t, clientB)
	if id := msgField(t, gotB, "id"); string(id) != "1" {
		t.Fatalf("B response id = %s, want 1 (original restored)", id)
	}
	if r := msgField(t, gotB, "result"); string(r) != `"toB"` {
		t.Fatalf("B result = %s, want toB", r)
	}

	// No cross-talk: each client got exactly its own response.
	if _, ok := readWithTimeout(t, clientA, 100*time.Millisecond); ok {
		t.Fatal("A received a stray extra response (broadcast instead of route)")
	}
	if _, ok := readWithTimeout(t, clientB, 100*time.Millisecond); ok {
		t.Fatal("B received a stray extra response (broadcast instead of route)")
	}
}

func TestHubLoadRouting(t *testing.T) {
	sock, path := newTestSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	attach := func() Conn {
		client := newTestClient(t, path)
		sc, err := sock.Accept()
		if err != nil {
			t.Fatalf("accept: %v", err)
		}
		hub.AddConn(sc)
		return client
	}
	clientA := attach()
	clientB := attach()

	if err := clientA.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{}}`)); err != nil {
		t.Fatalf("load write: %v", err)
	}
	loadA, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read load A: %v", err)
	}
	loadIDA, _ := extractRequestID(loadA)
	if err := clientB.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{}}`)); err != nil {
		t.Fatalf("load write B: %v", err)
	}

	noteA := json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a","update":{"sessionUpdate":"user_message_chunk"}}}`)
	if err := hub.WriteMessage(noteA); err != nil {
		t.Fatalf("replay A write: %v", err)
	}
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(loadIDA) + `,"result":{}}`)); err != nil {
		t.Fatalf("load A response: %v", err)
	}
	gotAUpdate := readJSON(t, clientA)
	if string(msgField(t, gotAUpdate, "method")) != `"session/update"` {
		t.Fatalf("A did not receive replay update: %s", gotAUpdate)
	}
	_ = readJSON(t, clientA)

	loadB, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read load B: %v", err)
	}
	loadIDB, _ := extractRequestID(loadB)
	noteB := json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"b","update":{"sessionUpdate":"user_message_chunk"}}}`)
	if err := hub.WriteMessage(noteB); err != nil {
		t.Fatalf("replay B write: %v", err)
	}
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(loadIDB) + `,"result":{}}`)); err != nil {
		t.Fatalf("load B response: %v", err)
	}
	gotBUpdate := readJSON(t, clientB)
	if string(msgField(t, gotBUpdate, "method")) != `"session/update"` {
		t.Fatalf("B did not receive replay update: %s", gotBUpdate)
	}
	_ = readJSON(t, clientB)

}

func TestHubLoadFailureBroadcastsBufferedUpdates(t *testing.T) {
	sock, path := newShortSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	attach := func() Conn {
		client := newTestClient(t, path)
		sc, err := sock.Accept()
		if err != nil {
			t.Fatalf("accept: %v", err)
		}
		hub.AddConn(sc)
		return client
	}
	clientA := attach()
	clientB := attach()
	if err := clientA.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{}}`)); err != nil {
		t.Fatalf("load write: %v", err)
	}
	load, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read load: %v", err)
	}
	loadID, _ := extractRequestID(load)
	note := json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk"}}}`)
	if err := hub.WriteMessage(note); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(loadID) + `,"error":{"code":-32600,"message":"busy"}}`)); err != nil {
		t.Fatalf("load error: %v", err)
	}
	for name, c := range map[string]Conn{"A": clientA, "B": clientB} {
		got := readJSON(t, c)
		if string(msgField(t, got, "method")) != `"session/update"` {
			t.Fatalf("%s did not receive buffered update: %s", name, got)
		}
	}
	if got := readJSON(t, clientA); len(msgField(t, got, "error")) == 0 {
		t.Fatalf("A did not receive load error: %s", got)
	}
}

func TestHubLoadDisconnectDropsReplay(t *testing.T) {
	sock, path := newShortSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	dial := func() (net.Conn, Conn) {
		client, err := net.Dial("unix", path)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		sc, err := sock.Accept()
		if err != nil {
			client.Close()
			t.Fatalf("accept: %v", err)
		}
		hub.AddConn(sc)
		return client, NewNetConn(client)
	}
	clientAConn, clientA := dial()
	defer clientAConn.Close()
	clientBConn, clientB := dial()
	defer clientBConn.Close()
	if err := clientA.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{}}`)); err != nil {
		t.Fatalf("load write: %v", err)
	}
	load, err := hub.ReadMessage()
	if err != nil {
		t.Fatalf("read load: %v", err)
	}
	loadID, _ := extractRequestID(load)
	if err := clientA.Close(); err != nil {
		t.Fatalf("close A: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		hub.mu.Lock()
		aborted := hub.activeLoad != nil && hub.activeLoad.aborted
		hub.mu.Unlock()
		if aborted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("load route was not marked aborted")
		}
		time.Sleep(time.Millisecond)
	}
	note := json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk"}}}`)
	if err := hub.WriteMessage(note); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := hub.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":` + string(loadID) + `,"result":{}}`)); err != nil {
		t.Fatalf("load response: %v", err)
	}
	if err := clientBConn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, err := clientB.ReadMessage(); err == nil {
		t.Fatal("B received replay after A disconnected")
	}

	// B must still be able to issue a request after A's route was removed.
	if err := clientB.WriteMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)); err != nil {
		t.Fatalf("B write: %v", err)
	}
	if msg, ok := readWithTimeout(t, hub, time.Second); !ok || requestMethod(msg) != "initialize" {
		t.Fatalf("hub did not deliver B's initialize: %s", msg)
	}
}

// TestHubBroadcastNotification verifies notifications (no id) fan out to every
// attached conn.
func TestHubBroadcastNotification(t *testing.T) {
	sock, path := newTestSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	attach := func() Conn {
		client := newTestClient(t, path)
		sc, err := sock.Accept()
		if err != nil {
			t.Fatalf("accept: %v", err)
		}
		hub.AddConn(sc)
		return client
	}
	clientA := attach()
	clientB := attach()

	note := json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk"}}}`)
	if err := hub.WriteMessage(note); err != nil {
		t.Fatalf("broadcast: %v", err)
	}

	for name, c := range map[string]Conn{"A": clientA, "B": clientB} {
		got := readJSON(t, c)
		if m := msgField(t, got, "method"); string(m) != `"session/update"` {
			t.Fatalf("%s broadcast method = %s, want session/update", name, m)
		}
	}
}

func newShortSocket(t *testing.T) (*UnixSocket, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "a")
	if err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "s")
	sock, err := NewUnixSocket(path)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatalf("new socket: %v", err)
	}
	t.Cleanup(func() {
		sock.Close()
		os.RemoveAll(dir)
	})
	return sock, path
}

// TestHubCloseUnblocksRead verifies Close makes a blocked ReadMessage return
// io.EOF.
func TestHubCloseUnblocksRead(t *testing.T) {
	sock, path := newTestSocket(t)
	defer sock.Close()
	hub := NewHub()
	defer hub.Close()

	client := newTestClient(t, path)
	sc, err := sock.Accept()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	hub.AddConn(sc)

	ch := make(chan error, 1)
	go func() {
		_, err := hub.ReadMessage()
		ch <- err
	}()
	time.Sleep(50 * time.Millisecond) // let the read block

	if err := hub.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case err := <-ch:
		if err != io.EOF {
			t.Fatalf("want io.EOF after Close, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock ReadMessage")
	}
	_ = client
}

// TestStdioCloseUnblocksRead verifies NewStdio.Close unblocks a blocked read
// with io.EOF (used to shut down the stdio ACP path cleanly).
func TestStdioCloseUnblocksRead(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := NewStdio(c1, c2)

	ch := make(chan error, 1)
	go func() {
		_, err := conn.ReadMessage()
		ch <- err
	}()
	time.Sleep(50 * time.Millisecond) // let the read block on the empty pipe

	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case err := <-ch:
		if err != io.EOF {
			t.Fatalf("want io.EOF after Close, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock ReadMessage")
	}
}

func TestHubCancelOwnedPromptOnly(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	aServer, aClient := net.Pipe()
	bServer, bClient := net.Pipe()
	defer aClient.Close()
	defer bClient.Close()
	hub.AddConn(NewNetConn(aServer))
	hub.AddConn(NewNetConn(bServer))
	a := NewNetConn(aClient)
	b := NewNetConn(bClient)
	go a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{}}`))
	prompt, err := hub.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	id, _ := extractRequestID(prompt)
	hub.AdmitPrompt(id)
	go func() {
		_ = b.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel","params":{}}`))
		_ = b.WriteMessage([]byte(`{"jsonrpc":"2.0","id":2,"method":"other"}`))
	}()
	msg, err := hub.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if requestMethod(msg) != "other" {
		t.Fatalf("foreign cancellation reached server: %s", msg)
	}
	go a.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel","params":{}}`))
	msg, err = hub.ReadMessage()
	if err != nil || requestMethod(msg) != "session/cancel" {
		t.Fatalf("owner cancellation: %s %v", msg, err)
	}
	go func() { _, _ = a.ReadMessage() }()
	if err := hub.WriteMessage([]byte(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":{}}`)); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel","params":{}}`))
		_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":3,"method":"other"}`))
	}()
	msg, err = hub.ReadMessage()
	if err != nil || requestMethod(msg) != "other" {
		t.Fatalf("stale cancellation reached server: %s %v", msg, err)
	}
}

func TestHubWakeOptIn(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	aServer, aClient := net.Pipe()
	bServer, bClient := net.Pipe()
	defer aClient.Close()
	defer bClient.Close()
	hub.AddConn(NewNetConn(aServer))
	hub.AddConn(NewNetConn(bServer))
	a := NewNetConn(aClient)
	b := NewNetConn(bClient)
	go a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"_meta":{"turn_correlation":true}}}`))
	m, err := hub.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	id, _ := extractRequestID(m)
	readDone := make(chan struct{})
	go func() { _, _ = a.ReadMessage(); close(readDone) }()
	if err := hub.WriteMessage([]byte(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":{}}`)); err != nil {
		t.Fatal(err)
	}
	<-readDone
	go b.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	if _, err := hub.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- hub.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"_task_wake_end","_meta":{"turn_id":"w","origin":"task_wake"}}}}`))
	}()
	if msg := readJSON(t, a); !json.Valid(msg) {
		t.Fatalf("bad update %s", msg)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("legacy peer received wake or broadcast blocked")
	}
	_ = b
}

func TestHubRejectedPromptCannotAcquireCancelOwnership(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	as, ac := net.Pipe()
	bs, bc := net.Pipe()
	defer ac.Close()
	defer bc.Close()
	hub.AddConn(NewNetConn(as))
	hub.AddConn(NewNetConn(bs))
	a, b := NewNetConn(ac), NewNetConn(bc)
	go a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt"}`))
	first, _ := hub.ReadMessage()
	firstID, _ := extractRequestID(first)
	hub.AdmitPrompt(firstID)
	go b.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt"}`))
	second, _ := hub.ReadMessage()
	secondID, _ := extractRequestID(second)
	responseRead := make(chan struct{})
	go func() { _, _ = a.ReadMessage(); close(responseRead) }()
	if err := hub.WriteMessage([]byte(`{"jsonrpc":"2.0","id":` + string(firstID) + `,"result":{}}`)); err != nil {
		t.Fatal(err)
	}
	<-responseRead
	go func() {
		_ = b.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel","params":{}}`))
		_ = b.WriteMessage([]byte(`{"jsonrpc":"2.0","id":3,"method":"other"}`))
	}()
	msg, _ := hub.ReadMessage()
	if requestMethod(msg) != "other" {
		t.Fatalf("rejected prompt claimed cancellation: %s (id %s)", msg, secondID)
	}
}

func TestHubEarlyCancelWaitsForPromptHandling(t *testing.T) {
	for _, previousOwner := range []bool{false, true} {
		t.Run(fmt.Sprintf("previous-owner-%t", previousOwner), func(t *testing.T) {
			hub := NewHub()
			defer hub.Close()
			as, ac := net.Pipe()
			bs, bc := net.Pipe()
			defer ac.Close()
			defer bc.Close()
			hub.AddConn(NewNetConn(as))
			hub.AddConn(NewNetConn(bs))
			a, b := NewNetConn(ac), NewNetConn(bc)
			if previousOwner {
				go func() { _ = b.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt"}`)) }()
				previous, err := hub.ReadMessage()
				if err != nil {
					t.Fatal(err)
				}
				id, _ := extractRequestID(previous)
				hub.AdmitPrompt(id)
			}
			go func() {
				_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":2,"method":"session/prompt"}`))
				_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel"}`))
				_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":3,"method":"marker"}`))
			}()
			prompt, err := hub.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			id, _ := extractRequestID(prompt)
			// Give the peer reader time to consume the immediately following cancel
			// before the server admits the prompt.
			time.Sleep(100 * time.Millisecond)
			hub.AdmitPrompt(id)
			cancel, err := hub.ReadMessage()
			if err != nil || requestMethod(cancel) != "session/cancel" {
				t.Fatalf("early cancel lost: %s (%v)", cancel, err)
			}
			if got := msgField(t, cancel, "_hub_prompt_id"); string(got) != string(id) {
				t.Fatalf("cancel identity = %s, want %s", got, id)
			}
		})
	}
}
