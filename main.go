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

type StoreData struct {
	Fuel []Price `json:"fuel"`
}

type Price struct {
	Price float32 `json:"currentPrice"`
	Fuel  string  `json:"type"`
}

type Cfg struct {
	PubUrl   string  `yaml:"pubUrl"`
	PrivUrl  string  `yaml:"privUrl"`
	AlertUrl string  `yaml:"alertUrl"`
	Db       string  `yaml:"db"`
	Debug    bool    `yaml:"debug"`
	Stores   [][]int `yaml:"stores"`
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

func getStoreData(id int, c Cfg) (StoreData, error) {
	var price StoreData
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	url := "https://api.kwiktrip.com/api/location/store/information/" + strconv.Itoa(id)
	req, _ := http.NewRequest(http.MethodGet, url, nil)

	r, err := client.Do(req)
	if err != nil {
		return price, err
	}

	if r.StatusCode != http.StatusOK {
		notify("error grabbing store data", c.AlertUrl)
	}

	err = json.NewDecoder(r.Body).Decode(&price)

	return price, nil
}

func priceCheck(p float32, s string, db *sql.DB, url string) error {
	var i float32
	query := fmt.Sprintf("SELECT currPrice FROM %s WHERE id=1", s)
	err := db.QueryRow(query).Scan(&i)
	if err != nil {
		return err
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
	return nil
}

func makeTable(db *sql.DB, s string) {
	db.Exec(fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (id INTEGER PRIMARY KEY AUTOINCREMENT, currPrice FLOAT32)", s))

	var i float32
	query := fmt.Sprintf("SELECT currPrice FROM %s WHERE id=1", s)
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
		notify(fmt.Sprintf("error opening sqlite database: %s", err), c.AlertUrl)
		return
	}
	defer db.Close()

	makeTable(db, "unlead")
	makeTable(db, "diesel")

	var url string
	for x := range(c.Stores) {
		if c.Debug {
			url = c.PrivUrl
		} else {
			if c.Stores[x][0] == 820 {
				url = c.PubUrl
			} else {
				url = fmt.Sprintf("%s%d", c.PubUrl, c.Stores[x][0])
			}
		}

		pr, err := getStoreData(c.Stores[x][1], c)
		if err != nil {
			notify(fmt.Sprintf("error getting store data: %s", err), c.AlertUrl)
		}

		for i := range pr.Fuel {
			if strings.Contains(pr.Fuel[i].Fuel, "DIESEL #2") {
				err = priceCheck(pr.Fuel[i].Price, "diesel", db, url)
			} else if strings.Contains(pr.Fuel[i].Fuel, "UNLEADED 87") {
				err = priceCheck(pr.Fuel[i].Price, "unlead", db, url)
			} else {
				err = nil
			}

			if err != nil {
				notify(fmt.Sprintf("error checking %s price, error: %s", pr.Fuel[i].Fuel, err), c.AlertUrl)
			}
		}
	}
}
