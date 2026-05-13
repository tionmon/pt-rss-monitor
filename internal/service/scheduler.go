package service

import (
	"log"
	"sync"
	"time"

	"pt-rss-monitor/internal/store"
)

type Scheduler struct {
	store        *store.Store
	core         *CoreService
	integrations *IntegrationService

	mu       sync.Mutex
	stop     chan struct{}
	running  bool
	perSource map[int]chan struct{}
}

func NewScheduler(st *store.Store, core *CoreService, integrations *IntegrationService) *Scheduler {
	return &Scheduler{
		store:        st,
		core:         core,
		integrations: integrations,
		stop:         make(chan struct{}),
		perSource:    make(map[int]chan struct{}),
	}
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	stop := s.stop
	s.mu.Unlock()

	go s.runGlobal(stop)
	go s.runWebDAV(stop)
	s.integrations.StartTelegramLoop(stop, func() int {
		count, _ := s.core.CheckSubscriptions()
		return count
	}, func(result TMDBResult) error {
		_, err := s.core.AddSubscriptionFromTMDB(result, nil)
		return err
	})

	s.ReloadSourceJobs()
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	close(s.stop)
	for _, ch := range s.perSource {
		close(ch)
	}
	s.perSource = map[int]chan struct{}{}
	s.running = false
	s.mu.Unlock()
}

func (s *Scheduler) RestartGlobal() {
	s.Stop()
	s.mu.Lock()
	s.stop = make(chan struct{})
	s.running = false
	s.mu.Unlock()
	s.Start()
}

func (s *Scheduler) ReloadSourceJobs() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	for _, ch := range s.perSource {
		close(ch)
	}
	s.perSource = map[int]chan struct{}{}
	stop := s.stop
	s.mu.Unlock()

	rows, err := s.store.QueryMaps(`SELECT id, refresh_interval FROM rss_sources WHERE enabled = 1 AND refresh_interval > 0`)
	if err != nil {
		log.Printf("reload source jobs failed: %v", err)
		return
	}

	for _, row := range rows {
		sourceID := store.AsInt(row["id"])
		interval := store.AsInt(row["refresh_interval"])
		if interval <= 0 {
			continue
		}
		sourceStop := make(chan struct{})
		s.mu.Lock()
		s.perSource[sourceID] = sourceStop
		s.mu.Unlock()
		go s.runSource(stop, sourceStop, sourceID, time.Duration(interval)*time.Minute)
	}
}

func (s *Scheduler) runGlobal(stop <-chan struct{}) {
	interval := store.AsInt(s.store.GetSetting("rss_refresh_interval", "300"))
	if interval < 60 {
		interval = 300
	}
	ticker := time.NewTicker(time.Duration(interval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if _, err := s.core.RefreshAllSources(); err != nil {
				log.Printf("global refresh failed: %v", err)
			}
		}
	}
}

func (s *Scheduler) runWebDAV(stop <-chan struct{}) {
	for {
		interval := store.AsInt(s.store.GetSetting("webdav_interval", "60"))
		if interval < 1 {
			interval = 60
		}

		select {
		case <-stop:
			return
		case <-time.After(time.Duration(interval) * time.Minute):
			if s.store.GetSetting("webdav_enabled", "0") == "1" {
				if _, msg := s.integrations.DoWebDAVBackup(); msg != "" {
					log.Printf("webdav backup: %s", msg)
				}
			}
		}
	}
}

func (s *Scheduler) runSource(stop, sourceStop <-chan struct{}, sourceID int, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-sourceStop:
			return
		case <-ticker.C:
			newCount, _, err := s.core.FetchAndParse(sourceID)
			if err != nil {
				log.Printf("source refresh failed: %v", err)
				continue
			}
			if newCount > 0 {
				if s.store.GetSetting("auto_identify", "1") == "1" {
					_, _ = s.core.IdentifyTorrents(newCount + 5)
				}
				_, _ = s.core.CheckRules()
				_, _ = s.core.CheckSubscriptions()
			}
		}
	}
}
