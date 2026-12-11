package main

import (
	"encoding/json"
	"fmt"
	flag "github.com/spf13/pflag"
	"go.yaml.in/yaml/v4"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type Store struct {
	gorm.Model
	True     int
	Unleaded float32
	Diesel   float32
}

type Notify struct {
	Store int
	Inst  string
	Fuel  string
	Price float32
}

type StoreData struct {
	Data []Fuel `json:"fuel"`
}

type Fuel struct {
	Price float32 `json:"currentPrice"`
	Name  string  `json:"type"`
}

type Cfg struct {
	Wg       *sync.WaitGroup
	PubUrl   string  `yaml:"pubUrl"`
	PrivUrl  string  `yaml:"privUrl"`
	AlertUrl string  `yaml:"alertUrl"`
	Db       string  `yaml:"db"`
	Debug    bool    `yaml:"debug"`
	Stores   [][]int `yaml:"stores"`
	UFloor   float32 `yaml:"unleadFloor"`
	DFloor   float32 `yaml:"dieselFloor"`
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
		Timeout: 15 * time.Second,
	}

	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func notifyGo(msg string, url string, c Cfg) {
	defer c.Wg.Done()
	client := http.Client{
		Timeout: 15 * time.Second,
	}

	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func notifyList(n []Notify, c Cfg) {
	var m string
	var url string
	for i := range n {
		m = fmt.Sprintf("%s %s price: $%.3f", n[i].Inst, n[i].Fuel, n[i].Price)
		if c.Debug {
			url = c.PrivUrl
			m = fmt.Sprintf("%s, store: %d", m, n[i].Store)
		} else {
			if n[i].Store == 820 {
				url = c.PubUrl
			} else {
				url = fmt.Sprintf("%s%d", c.PubUrl, n[i].Store)
			}
		}
		c.Wg.Add(1)
		notifyGo(m, url, c)
	}
}

func data(s int, ch chan map[int]map[string]float32, client *http.Client, c Cfg) {
	defer c.Wg.Done()

	var p StoreData

	url := fmt.Sprintf("https://api.kwiktrip.com/api/location/store/information/%d", s)
	req, _ := http.NewRequest(http.MethodGet, url, nil)

	r, err := client.Do(req)
	if r.StatusCode != http.StatusOK {
		notify("error grabbing store data", c.AlertUrl)
	}
	if err != nil {
		panic(err)
	}

	err = json.NewDecoder(r.Body).Decode(&p)

	sd := make(map[int]map[string]float32)
	sd[s] = make(map[string]float32)

	for j := range p.Data {
		switch {
		case strings.Contains(p.Data[j].Name, "DIESEL #2"):
			sd[s]["diesel"] = p.Data[j].Price
		case strings.Contains(p.Data[j].Name, "UNLEADED 87"):
			sd[s]["unlead"] = p.Data[j].Price
		}
	}

	ch <- sd
}

func getStoreData(s [][]int, c Cfg) (map[int]map[string]float32, error) {
	var k []int
	var sd map[int]map[string]float32

	ch := make(chan map[int]map[string]float32)

	for i := range s {
		k = append(k, s[i][1])
	}
	slices.Sort(k)
	k = slices.Compact(k)
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	for _, i := range k {
		c.Wg.Add(1)
		go data(i, ch, client, c)
	}

	go func() {
		c.Wg.Wait()
		close(ch)
	}()

	for i := range ch {
		switch {
		case sd != nil:
			maps.Copy(sd, i)
		default:
			sd = i
		}
	}
	return sd, nil
}

func check(st Store, s int, k float32, t float32, f float32, fl string, db *gorm.DB, ch chan Notify, c Cfg) {
	defer c.Wg.Done()

	fmt.Println(k, t)
	var i string

	if k != t && k >= f {
		if k < t {
			i = "lower"
		} else if k > t {
			i = "raise"
		}

		if !c.Debug {
			db.Model(&st).Update(fl, k)
		}
			ch <- Notify{Store: s, Inst: i, Fuel: fl, Price: k}
	}
}

func priceCheck(sd map[int]map[string]float32, db *gorm.DB, c Cfg) ([]Notify, error) {
	var n []Notify
	ch := make(chan Notify, len(c.Stores))

	for _, i := range c.Stores {
		var store Store
		u := sd[i[1]]["unlead"]
		d := sd[i[1]]["diesel"]

		result := db.Where("true = ?", i[0]).Limit(1).Find(&store)

		if result.RowsAffected > 0 {
			c.Wg.Add(2)

			go check(store, i[0], u, (store.Unleaded), c.UFloor, "unleaded", db, ch, c)
			go check(store, i[0], d, store.Diesel, c.DFloor, "diesel", db, ch, c)
		} else {
			fmt.Println("added shit")
			db.Create(&Store{True: i[0], Unleaded: u, Diesel: d})
		}
	}

	go func() {
		c.Wg.Wait()
		close(ch)
	}()

	for i := range ch {
		n = append(n, i)
	}

	return n, nil
}

func main() {
	conf := flag.String("config", "config.yaml", "location of config file")
	flag.Parse()

	c := getConfig(*conf)

	c.Wg = &sync.WaitGroup{}

	db, err := gorm.Open(sqlite.Open(c.Db), &gorm.Config{})
	if err != nil {
		notify(fmt.Sprintf("error opening sqlite database: %s", err), c.AlertUrl)
		return
	}

	db.AutoMigrate(&Store{})

	sd, err := getStoreData(c.Stores, c)
	c.Wg.Wait()

	if c.Debug {
		for i := range sd {
			sd[i]["unlead"] = rand.Float32() * 10
			sd[i]["diesel"] = rand.Float32() * 10
		}
	}
	fmt.Println(sd)
	n, err := priceCheck(sd, db, c)
	c.Wg.Wait()

	if err != nil {
		notify(fmt.Sprintf("error checking price: %s", err), c.AlertUrl)
		return
	}
	notifyList(n, c)
	c.Wg.Wait()
}
