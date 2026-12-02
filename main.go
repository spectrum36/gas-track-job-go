package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	flag "github.com/spf13/pflag"
	"go.yaml.in/yaml/v4"
	_ "modernc.org/sqlite"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type Params struct {
	Lat  string
	Long string
	Lim  string
}

type Stores struct {
	Stores []Store `json:"stores"`
}

type Store struct {
	Id int `json:"id"`
}

type StoreData struct {
	Fuel []Price `json:"fuel"`
}

type Price struct {
	Price float32 `json:"currentPrice"`
}

type Cfg struct {
	PubUrl   string `yaml:"pubUrl"`
	PrivUrl  string `yaml:"privUrl"`
	AlertUrl string `yaml:"alertUrl"`
	Db       string `yaml:"db"`
	Debug    bool   `yaml:"debug"`
}

func getConfig(conf string) Cfg {
	data, err := os.ReadFile(conf)
	if err != nil {
		panic(err)
	}

	var c Cfg
	err = yaml.Unmarshal(data, &c)
	if err != nil {
		panic(err)
	}

	return c
}

func notify(msg string, url string) {
	client := http.Client{
		Timeout: 10 * time.Second,
	}

	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func getStore(p Params, c Cfg) Stores {
	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	req, _ := http.NewRequest(http.MethodGet, "https://api.kwiktrip.com/api/stores/nearby", nil)

	q := req.URL.Query()
	q.Add("latitude", p.Lat)
	q.Add("longitude", p.Long)
	q.Add("limit", p.Lim)
	req.URL.RawQuery = q.Encode()
	r, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer r.Body.Close()

	if r.StatusCode != http.StatusOK {
		/* TODO add ntfy alert */
	}

	var store Stores
	err = json.NewDecoder(r.Body).Decode(&store)

	return store
}

func getStoreData(id int, c Cfg) StoreData {
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	url := "https://api.kwiktrip.com/api/location/store/information/" + strconv.Itoa(id)
	req, _ := http.NewRequest(http.MethodGet, url, nil)

	r, err := client.Do(req)
	if err != nil {
		panic(err)
	}

	if r.StatusCode != http.StatusOK {
		/* TODO add ntfy alert */
	}

	var price StoreData
	err = json.NewDecoder(r.Body).Decode(&price)

	return price
}

func priceCheck(p float32, s string, db *sql.DB, c Cfg) {
	var url string
	if c.Debug {
		url = c.PrivUrl
	} else {
		url = c.PubUrl
	}

	var i float32
	query := fmt.Sprintf("SELECT currPrice FROM %s WHERE id=1", s)
	err := db.QueryRow(query).Scan(&i)
	if err != nil {
		panic(err)
	}

	var ntfy string
	if i < p {
		query = fmt.Sprintf("UPDATE %s SET currPrice = %.3f WHERE id=1", s, p)
		db.Exec(query)
		ntfy = fmt.Sprintf("lower %s, price: %.3f", s, p)
		notify(ntfy, url)
	} else if i > p {
		query = fmt.Sprintf("UPDATE %s SET currPrice = %.3f WHERE id=1", s, p)
		db.Exec(query)
		ntfy = fmt.Sprintf("raise %s, price: %.3f", s, p)
		notify(ntfy, url)
	}
}

func makeTable(db *sql.DB, s string) {
	query := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (id INTEGER PRIMARY KEY AUTOINCREMENT, currPrice FLOAT32)", s)
	db.Exec(query)

	var i float32
	query = fmt.Sprintf("SELECT currPrice FROM %s WHERE id=1", s)
	err := db.QueryRow(query).Scan(&i)

	if err == sql.ErrNoRows {
		query = fmt.Sprintf("INSERT INTO %s (currPrice) VALUES (999)", s)
		db.Exec(query)
	}
}

func main() {
	conf := flag.String("config", "config.yaml", "location of config file")
	flag.Parse()

	c := getConfig(*conf)

	db, err := sql.Open("sqlite", c.Db)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	makeTable(db, "unlead")
	makeTable(db, "diesel")

	p := Params{
		Lat:  "44.512947",
		Long: "-87.960007",
		Lim:  "1",
	}
	s := getStore(p, c)

	pr := getStoreData(s.Stores[0].Id, c)

	priceCheck(pr.Fuel[0].Price, "unlead", db, c)
	priceCheck(pr.Fuel[4].Price, "diesel", db, c)
}
