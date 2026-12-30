package com.notesmd.notes.service;

import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.spy;
import static org.mockito.Mockito.verify;

import com.notesmd.notes.config.AuthProperties;
import com.notesmd.notes.dto.AuthCredentialsRequest;
import com.notesmd.notes.exception.InvalidCredentialsException;
import com.notesmd.notes.repository.NoteRepository;
import com.notesmd.notes.repository.UserRepository;
import com.notesmd.notes.security.JwtTokenService;
import com.notesmd.notes.security.LoginThrottle;
import org.junit.jupiter.api.Test;
import org.springframework.security.crypto.bcrypt.BCryptPasswordEncoder;
import org.springframework.security.crypto.password.PasswordEncoder;

class UnknownUsernameSignInTest {

    /** Without this check, sign-in answers unknown usernames much faster and so reveals which ones exist. */
    @Test
    void checksAPasswordHashEvenWhenNoUserMatches() {
        PasswordEncoder passwordEncoder = spy(new BCryptPasswordEncoder());
        AuthService authService = new AuthService(
                mock(UserRepository.class),
                mock(NoteRepository.class),
                passwordEncoder,
                mock(JwtTokenService.class),
                mock(LoginThrottle.class),
                new AuthProperties());

        assertThatThrownBy(() -> authService.login(new AuthCredentialsRequest("nobody", "password12"), "192.0.2.1"))
                .isInstanceOf(InvalidCredentialsException.class);

        verify(passwordEncoder).matches(eq("password12"), anyString());
    }
}
