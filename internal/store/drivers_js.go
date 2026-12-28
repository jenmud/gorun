package store

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"syscall/js"
)

// In a web page the history is an SQLite database in JavaScript: the page sets gorunSQLite(path) to
// return an open sql.js Database (https://sql.js.org), which keeps its data while the page is open.

func init() { sql.Register("sqlite", jsDriver{}) }

func mysqlDSN(string) (string, error) {
	return "", errors.New("a web page can't connect to MySQL")
}

type jsDriver struct{}

func (jsDriver) Open(path string) (_ sqldriver.Conn, err error) {
	open := js.Global().Get("gorunSQLite")
	if open.Type() != js.TypeFunction {
		return nil, errors.New("this page keeps no history")
	}
	defer catch(&err)
	return &jsConn{open.Invoke(path)}, nil
}

// catch turns an exception JavaScript threw into err.
func catch(err *error) {
	switch r := recover().(type) {
	case nil:
	case js.Error:
		*err = r
	default:
		panic(r)
	}
}

type jsConn struct{ db js.Value }

func (c *jsConn) Close() error { return nil } // the page keeps the data

func (c *jsConn) Begin() (sqldriver.Tx, error) {
	_, err := c.ExecContext(context.Background(), "BEGIN", nil)
	return jsTx{c}, err
}

func (c *jsConn) Prepare(query string) (sqldriver.Stmt, error) { return &jsStmt{c, query}, nil }

func (c *jsConn) ExecContext(_ context.Context, query string, args []sqldriver.NamedValue) (_ sqldriver.Result, err error) {
	defer catch(&err)
	c.db.Call("run", query, jsArgs(args))
	return sqldriver.RowsAffected(c.db.Call("getRowsModified").Int()), nil
}

func (c *jsConn) QueryContext(_ context.Context, query string, args []sqldriver.NamedValue) (_ sqldriver.Rows, err error) {
	defer catch(&err)
	st := c.db.Call("prepare", query)
	defer st.Call("free")
	st.Call("bind", jsArgs(args))
	names := st.Call("getColumnNames")
	rows := &jsRows{}
	for i := range names.Length() {
		rows.cols = append(rows.cols, names.Index(i).String())
	}
	for st.Call("step").Bool() {
		vals := st.Call("get")
		row := make([]sqldriver.Value, vals.Length())
		for i := range row {
			row[i] = goValue(vals.Index(i))
		}
		rows.rows = append(rows.rows, row)
	}
	return rows, nil
}

type jsTx struct{ c *jsConn }

func (t jsTx) end(how string) error {
	_, err := t.c.ExecContext(context.Background(), how, nil)
	return err
}
func (t jsTx) Commit() error   { return t.end("COMMIT") }
func (t jsTx) Rollback() error { return t.end("ROLLBACK") }

type jsStmt struct {
	c     *jsConn
	query string
}

func (s *jsStmt) Close() error  { return nil }
func (s *jsStmt) NumInput() int { return -1 }
func (s *jsStmt) Exec(args []sqldriver.Value) (sqldriver.Result, error) {
	return s.c.ExecContext(context.Background(), s.query, named(args))
}
func (s *jsStmt) Query(args []sqldriver.Value) (sqldriver.Rows, error) {
	return s.c.QueryContext(context.Background(), s.query, named(args))
}

func named(args []sqldriver.Value) []sqldriver.NamedValue {
	out := make([]sqldriver.NamedValue, len(args))
	for i, a := range args {
		out[i] = sqldriver.NamedValue{Ordinal: i + 1, Value: a}
	}
	return out
}

type jsRows struct {
	cols []string
	rows [][]sqldriver.Value
}

func (r *jsRows) Columns() []string { return r.cols }
func (r *jsRows) Close() error      { return nil }
func (r *jsRows) Next(dest []sqldriver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

func jsArgs(args []sqldriver.NamedValue) js.Value {
	out := js.Global().Get("Array").New(len(args))
	for i, a := range args {
		switch v := a.Value.(type) {
		case []byte:
			b := js.Global().Get("Uint8Array").New(len(v))
			js.CopyBytesToJS(b, v)
			out.SetIndex(i, b)
		case nil, bool, int64, float64, string:
			out.SetIndex(i, v)
		default:
			out.SetIndex(i, fmt.Sprint(v))
		}
	}
	return out
}

func goValue(v js.Value) sqldriver.Value {
	switch v.Type() {
	case js.TypeNumber:
		if f := v.Float(); f != math.Trunc(f) {
			return f
		}
		return int64(v.Float())
	case js.TypeString:
		return v.String()
	case js.TypeObject:
		b := make([]byte, v.Length())
		js.CopyBytesToGo(b, v)
		return b
	}
	return nil
}
